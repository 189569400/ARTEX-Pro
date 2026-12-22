#!/usr/bin/env python3
"""在无网络的 rootless Docker 临时库中执行控制面和证据回归。"""

import json
import os
import re
import shutil
import subprocess
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path
from urllib.parse import urlencode

from test_sandbox_evidence import ROOT, verify_results

DOCKER = ["docker", "--context", "rootless"]
SOCKET = "/run/artex-test"
PGDATA = "/var/lib/postgresql/data"

# 恢复流程会加载库中全部任务，需要与其他测试的任务分开。
RESTART_TESTS = ("TestRunnerIntegrityPausePersistenceFailureSurvivesRestart",)
SUITES = {
    "server": (
        "TestRunnerIntegrityUnconfirmedReleaseKeepsTaskPaused",
        "TestTripHoneypotPersistsTaskLocalPausePostgresIntegration",
        "TestTaskRunWindowKeepsIntegrityPausePostgresIntegration",
        "TestSandboxNetworkPoolPolicyPostgresIntegration",
        "TestSandboxEgressEnforcesTaskPortScopeForAssetsAndAuthorizedScopes",
        "TestSandboxEgressAllowsAutonomousDestinationsWhenAntiHoneypotEnabled",
        "TestSandboxEgressRestrictsInducedRulesAndInternalDestinations",
        "TestTargetInducedEgressRestrictionPolicy",
        "TestFindingDeliveryReportIsolationAndEvidenceVersion",
        "TestFindingTrafficAPIAndExport",
        "TestFindingTrafficArchiveV3RoundTripAndRetry",
        "TestFindingTrafficFailedReportDoesNotTrigger",
        "TestFindingTrafficUTF8SegmentsAndInheritedWrites",
        "TestTaskReportDisclosesOnlyActualFindingOverflow",
        "TestTaskReportFindingsExcludeRelatedTaskContext",
        "TestTaskReportPreservesEvidenceAcrossIsolationModes",
        "TestTaskReportScopesAssetCounts",
    ),
    "evidence": (
        "TestEvidenceAtomicFailuresAndLegacy",
        "TestEvidenceBindingLifecycle",
        "TestEvidenceCheckTracksBoundVersion",
        "TestEvidenceConcurrentBindAndDelete",
        "TestEvidenceGCGraceAndActiveRestore",
    ),
}


def docker(*args):
    result = subprocess.run([*DOCKER, *args], capture_output=True, text=True, timeout=45)
    if result.returncode != 0:
        raise SystemExit(f"Docker {args[0]} 失败，退出码 {result.returncode}")
    return result.stdout.strip()


@contextmanager
def isolated_cluster():
    endpoint = docker("context", "inspect", "rootless", "--format", "{{.Endpoints.docker.Host}}")
    if not endpoint.startswith("unix:///"):
        raise SystemExit("测试仅允许本机 Unix 套接字上的 Docker")
    if "name=rootless" not in docker("info", "--format", "{{json .SecurityOptions}}"):
        raise SystemExit("测试需要本机 rootless Docker")
    with tempfile.TemporaryDirectory(prefix="artex-pg-test-", dir="/tmp") as temp:
        work = Path(temp)
        sock = work / "socket"
        sock.mkdir()
        # 私有上级目录仅限当前用户，子目录允许映射后的容器用户创建套接字。
        sock.chmod(0o733)
        # rootless 用户映射为容器内的 root，peer 校验本机身份。数据库进程用 postgres 用户运行。
        cid = docker(
            "run", "--detach", "--rm", "--pull=never", "--name", work.name,
            "--network=none", "--user=postgres", "--read-only", "--cap-drop=ALL",
            "--security-opt=no-new-privileges", "--pids-limit=128", "--memory=512m",
            "--tmpfs", PGDATA + ":rw,nodev,nosuid,noexec,mode=1777,size=384m",
            "--volume", f"{sock}:{SOCKET}:rw,Z", "--entrypoint", "sh", "postgres:17-alpine",
            "-ec", 'initdb -D "$1/data" --encoding=UTF8 --no-locale -U root '
            '--auth-local=peer --auth-host=reject >/dev/null && '
            'exec postgres -D "$1/data" -k "$2" -c listen_addresses=',
            "init", PGDATA, SOCKET,
        )
        if not re.fullmatch("[0-9a-f]{64}", cid):
            raise SystemExit("临时容器标识无效")
        try:
            for _ in range(150):
                if (sock / ".s.PGSQL.5432").is_socket():
                    ready = subprocess.run(
                        [*DOCKER, "exec", "--user=0", cid, "pg_isready", "-h", SOCKET, "-d", "postgres"],
                        capture_output=True, timeout=5,
                    )
                    if ready.returncode == 0:
                        break
                time.sleep(0.1)
            else:
                raise SystemExit("无网络临时库未在时限内就绪")
            network = docker("inspect", "--format", "{{.HostConfig.NetworkMode}}", cid)
            listening = docker("exec", "--user=0", cid, "psql", "-h", SOCKET, "-d", "postgres",
                               "-Atc", "SHOW listen_addresses")
            if network != "none" or listening:
                raise SystemExit("临时库未处于仅本地套接字模式")
            yield work, sock, cid
        finally:
            if docker("ps", "-aq", "--filter", "id=" + cid):
                docker("stop", "--timeout=5", cid)
            for _ in range(30):
                if not docker("ps", "-aq", "--filter", "id=" + cid):
                    break
                time.sleep(0.1)
            else:
                raise SystemExit("本次测试容器尚未回收")
            print("临时数据库容器已回收", flush=True)


def run_suite(package, names, work, sock, cid, *, group=None):
    group = group or package

    def new_database(kind):
        name = f"artex_test_{group}_{kind}"
        docker("exec", "--user=0", cid, "createdb", "-h", SOCKET, name)
        params = urlencode({"host": str(sock), "sslmode": "disable"})
        return f"postgres://root@/{name}?{params}"

    go = shutil.which("go")
    if not go:
        raise SystemExit("缺少本地 Go 工具链")
    caches = subprocess.check_output(
        ["env", "GOTOOLCHAIN=local", "GOPROXY=off", go, "env", "-json", "GOCACHE", "GOMODCACHE"],
        cwd=ROOT, text=True,
    )
    # 只继承依赖与构建缓存的位置，避免读取现有应用配置、数据库连接和凭据。
    env = {
        **json.loads(caches),
        "HOME": str(work), "TMPDIR": str(work.parent),
        "PATH": str(Path(go).parent) + os.pathsep + os.defpath,
        "GOTOOLCHAIN": "local", "GOPROXY": "off", "GONOPROXY": "none",
        "ARTEX_CONFIG": os.devnull,
        "ARTEX_PG_DSN": new_database("app"),
        "ARTEX_TEST_PG_DSN": new_database("integration"),
    }
    result = subprocess.run(
        [go, "test", "-mod=readonly", "-race", "-count=1", "-timeout=150s", "-json",
         "-run", "^(" + "|".join(names) + ")$", "./" + package],
        cwd=ROOT, env=env, capture_output=True, timeout=240,
    )
    count = verify_results(package, names, result.stdout)
    if result.returncode:
        raise SystemExit(f"{package} 进程异常退出，退出码 {result.returncode}")
    print(f"{group} 通过 {count} 项", flush=True)
    return count


if __name__ == "__main__":
    with isolated_cluster() as cluster:
        total = run_suite("server", RESTART_TESTS, *cluster, group="server_restart")
        total += sum(run_suite(package, names, *cluster) for package, names in SUITES.items())
    print(f"共通过 {total} 项隔离数据库测试")
