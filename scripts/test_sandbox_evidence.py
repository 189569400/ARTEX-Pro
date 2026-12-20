#!/usr/bin/env python3
"""在开发虚拟机离线复核沙箱与报告证据，按顶层测试计数。"""

import json
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

# 只运行逐项核对过的用例，避免宽泛匹配新增的部署或数据库集成测试。
SUITES = {
    "agent": (
        "TestRemoteRunnerReportsOnlyClassifiedIntegritySignal",
        "TestRemoteRunnerReportsRuntimeIntegritySignal",
    ),
    "db": (
        "TestSanitizeEgressTargetPath",
        "TestValidateTaskSecurityEventClassifiesAndBoundsText",
        "TestValidateTaskSecurityEventRejectsRawDetail",
        "TestValidateTaskSecurityEventRejectsUnclassifiedInput",
    ),
    "sandbox/testdata/tasknetwork": ("TestUnreachableRequiresDialEvidence",),
    "sandbox": (
        "TestDockerSupervisorBindingDiscardsSupersededResults",
        "TestDockerSupervisorDisconnectsSandboxNetworkWhenEgressRevocationFails",
        "TestDockerSupervisorFrozenProcessCheckYieldsToControl",
        "TestDockerSupervisorIgnoresStatsFromReplacedRunner",
        "TestDockerSupervisorMetricsDiscardSupersededFreeze",
        "TestDockerSupervisorMetricsExcludeMissingRunner",
        "TestDockerSupervisorMetricsRecheckPausedRunner",
        "TestDockerSupervisorMetricsRecheckUnconfirmedPause",
        "TestDockerSupervisorMetricsSamplesActiveRunner",
        "TestDockerSupervisorPauseRejectsContainerOwnedByAnotherTask",
        "TestDockerSupervisorReadyRejectsHostReachableNetwork",
        "TestDockerSupervisorReadyRejectsNonInternalNetwork",
        "TestDockerSupervisorStartUsesOnlyFixedHardenedArgs",
        "TestDockerSupervisorVerifiesFrozenProcessList",
        "TestEgressAdminRejectsConflictingRunnerRegistrations",
        "TestEgressProxyRejectsUnregisteredAndProtectedDestinationsBeforePolicy",
        "TestEgressUnregisterAndCloseClosesOnlyTheRequestedTaskTunnel",
        "TestRunnerCleanupRetainsIdentityOnFailure",
        "TestRunnerMountAndResourceBoundary",
        "TestRunnerRejectsUnsafeDeploymentInputs",
        "TestRunnerRuntimeConfig",
        "TestRunnerRuntimeIgnoresRequestOverrides",
        "TestRunnerRuntimeReady",
        "TestRunnerRuntimeRejectsIncompatiblePausedContainer",
        "TestRunnerRuntimeRequiresDockerConfirmation",
        "TestSandboxEgressRejectsMixedProtectedAddresses",
        "TestSandboxEgressStripsPrivateRequestMetadata",
        "TestSandboxLifecycleRejectsUnsignedAndExpired",
        "TestTaskNetworkRefusesUnknownMemberOrChangedOwnership",
        "TestTaskNetworkRejectsExtraInterfaceBeforeRegistration",
        "TestTaskNetworkRejectsTargetScopeOverlapBeforeDocker",
        "TestTaskNetworkRequiresProtectedAddressPool",
    ),
    "runner": (
        "TestCommandOutputBufferRetainsOnlyBoundedPrefix",
        "TestRunnerCommandMarksLargeOutputTruncated",
        "TestRunnerEnvironmentDoesNotInheritControlValues",
        "TestRunnerEnvironmentExposesOnlyConfiguredSkillsSnapshot",
        "TestRunnerEnvironmentUsesOnlySandboxInputs",
        "TestRunnerPauseDrainsWorkAndRequiresResumeBeforeNewCapabilities",
        "TestRunnerRejectsModifiedCommandPayloadWithoutConsumingCapability",
        "TestRunnerRejectsModifiedFilePayloadWithoutConsumingCapability",
        "TestRunnerReturnsIntegrityEventWhenTaskScratchIsReplaced",
        "TestRunnerScratchFileOperationsStayInsideIntentBoundary",
        "TestRunnerSignerRejectsPublicKeyWithinPrivateDirectory",
        "TestRunnerStopsCommandWhenWorkspaceIntegrityChanges",
    ),
    "traffic": (
        "TestSandboxCapabilityRoutesRecordedHTTPThroughDedicatedUpstream",
        "TestSandboxRequestHeadersStayInsideProxyBoundary",
    ),
    "report": (
        "TestFindingExportsLeaveNormalTitlesUnchanged",
        "TestFindingExportsMarkSuspectedHoneypotTitles",
        "TestMarkdownDisclosesIncompleteFindingWindow",
        "TestMarkdownDistinguishesMissingTaskEvidence",
        "TestMarkdownKeepsEvidenceInsideLiteralBlocks",
        "TestMarkdownKeepsUnassessedReasonWithoutQuotes",
        "TestMarkdownListsSuppressedHoneypotTitleWithoutDetails",
        "TestMarkdownMarksSuspectedHoneypotFinding",
        "TestMarkdownReportsHoneypotProbeStatusAndUniqueEndpointCounts",
        "TestMarkdownReportsMarkedShareAndUnmarkedEndpoints",
        "TestMarkdownReportsSensitiveHoneypotCaptureAttribution",
        "TestMarkdownSeparatesEvidenceQuotesFromReviewStatus",
        "TestMarkdownUnassessedReferenceStaysOnOneLine",
        "TestMarkdownUsesGeneralSecurityReportTitle",
    ),
    "server": (
        "TestCheckAntiHoneypotRunnerRequiresReadyRemoteEndpoint",
        "TestDeliveryPacketFencePreservesMarkdownInHTTPBody",
        "TestDeliveryReportWithoutBoundTrafficDoesNotInventPackets",
        "TestDeliveryTrafficEvidenceMarksMissingAndBinaryMaterial",
        "TestDeliveryTrafficEvidencePairsSeparatePacketsWithinEvidenceSection",
        "TestDeliveryTrafficEvidenceRejectsOversizeOrDamagedBodies",
        "TestIsolatedTaskSandboxLifecycleFailsClosedWithoutDedicatedRunner",
        "TestNormalizeSandboxEgressHost",
        "TestResolvedStartedSandboxTaskRequiresFreshRunnerSnapshotToShowPaused",
        "TestSandboxEgressPolicyRouteIsExact",
        "TestSandboxEgressPolicyUsesDedicatedToken",
        "TestSandboxEgressPortAllowlistIsExactAcrossProtocols",
        "TestSandboxEgressTunnelCannotBypassBlockedURL",
        "TestSandboxNetworkPoolPolicyRequiresTokenAndAvailableStore",
        "TestSandboxPauseRequiresSupervisorForIsolatedTask",
        "TestSandboxTestDSNRequiresLocalTestDatabase",
        "TestStripDeliveryTrafficEvidenceIgnoresMarkerInsideHTTPPacket",
        "TestTaskRunnerConcurrentSamplesKeepLatest",
        "TestTaskRunnerExistsUsesLatestSupervisorSnapshot",
        "TestTaskRunnerFreezeEvidenceUsesCollectionTime",
        "TestTaskRunnerPartialContradictionRevokesActive",
        "TestTaskRunnerPartialContradictionRevokesFreeze",
        "TestTaskRunnerPartialEvidenceExpiresPerTask",
        "TestTaskRunnerPartialLiveEvidenceCannotExtendFreeze",
        "TestTaskRunnerPartialLiveEvidenceOverridesRelease",
        "TestTaskRunnerPartialOverviewCannotConfirmRelease",
        "TestTaskRunnerPauseRequiresFreshConfirmation",
        "TestTaskRunnerPauseWithoutContainerOrControl",
        "TestTaskRunnerPausedRequiresConfirmedLiveSandbox",
        "TestTaskRunnerRemovalChecksPostCloseSample",
        "TestTaskRunnerUnconfirmedPauseIsNeitherActiveNorFrozen",
        "TestTaskRunnerUnfrozenDistinguishesFrozenSandbox",
        "TestTaskRuntimeAvailableAntiHoneypotRequiresDedicatedRunner",
        "TestTripHoneypotCancelsTaskBeforeAuditAvailability",
        "TestValidRunnerIntegritySignalRootFilesystemFailure",
    ),
}


def verify_results(package, names, output):
    passed = set()
    incomplete = set()
    for line in output.splitlines():
        try:
            event = json.loads(line)
            action = event["Action"]
        except (json.JSONDecodeError, UnicodeDecodeError, KeyError, TypeError):
            raise SystemExit(f"{package} 无法解析 Go 测试事件") from None
        name = event.get("Test", "")
        if action in ("skip", "fail"):
            parent = name.partition("/")[0]
            incomplete.add(parent if parent in names else package)
        elif action == "pass" and name in names:
            passed.add(name)
    incomplete.update(set(names) - passed)
    if incomplete:
        raise SystemExit(f"{package} 缺失、跳过或失败的检查有 " + ", ".join(sorted(incomplete)))
    return len(passed)


def run_suite(package, names):
    # 多个包的 TestMain 会尝试连接数据库，离线回归不继承普通库或集成库的连接信息。
    command = [
        "env", "-u", "ARTEX_PG_DSN", "-u", "ARTEX_TEST_PG_DSN", "ARTEX_CONFIG=/dev/null",
        "GOPROXY=off", "GONOPROXY=none", "GOTOOLCHAIN=local",
        "go", "test", "-mod=readonly", "-race", "-count=1", "-timeout=90s",
        "-json", "-run", "^(" + "|".join(names) + ")$", "./" + package,
    ]
    result = subprocess.run(command, cwd=ROOT, capture_output=True)
    if result.returncode and not result.stdout:
        raise SystemExit(f"{package} 无测试输出，请检查离线依赖和 Go 工具链")
    # 仅输出测试名与结果，原始测试日志可能带有环境信息或报文内容。
    count = verify_results(package, names, result.stdout)
    if result.returncode:
        raise SystemExit(f"{package} 测试进程异常退出，退出码 {result.returncode}")
    print(f"{package} 通过 {count} 项", flush=True)
    return count


if __name__ == "__main__":
    total = sum(run_suite(package, names) for package, names in SUITES.items())
    print(f"共通过 {total} 项顶层测试")
