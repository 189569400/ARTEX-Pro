"use client";

import * as React from "react";

import { useSearchParams } from "next/navigation";

import {
  BellIcon,
  CableIcon,
  ChevronRight,
  CpuIcon,
  FlaskConicalIcon,
  KeyboardIcon,
  Link2Icon,
  RadioTowerIcon,
  SearchIcon,
  ShieldAlertIcon,
  SquareTerminalIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import { CHAT_SEND_MODE_OPTIONS, type ChatSendMode, setChatSendMode, useChatSendMode } from "@/lib/chat-send-mode";
import type { HoneypotAvoidanceMetrics, SandboxProfile, Settings } from "@/lib/types";
import { type SettingsSection, settingsSections } from "@/navigation/settings";

import CyberspaceSearchSettings from "./_components/cyberspace-search";
import { SettingsNavigation } from "./_components/settings-navigation";
import { UpdateCard } from "./_components/update-card";

const useIsomorphicLayoutEffect = typeof window === "undefined" ? React.useEffect : React.useLayoutEffect;
const settingsSkeletonCards = ["settings-1", "settings-2"];
const defaultSandboxProfile: SandboxProfile = {
  cpu_cores: 1,
  memory_gib: 1,
  pids: 256,
  artifact_total_gib: 2,
  artifact_max_files: 256,
};

function SettingsLoading() {
  return (
    <div role="status" aria-label="正在读取系统配置" aria-busy="true" className="space-y-4">
      {settingsSkeletonCards.map((id) => (
        <div key={id} className="space-y-4 rounded-xl border p-5">
          <div className="h-5 w-36 animate-pulse rounded bg-muted" />
          <div className="h-4 w-full animate-pulse rounded bg-muted" />
          <div className="h-4 w-4/5 animate-pulse rounded bg-muted" />
          <div className="h-9 w-1/2 animate-pulse rounded bg-muted" />
        </div>
      ))}
    </div>
  );
}

export default function SystemSettingsPage() {
  return (
    <React.Suspense fallback={<SettingsLoading />}>
      <SettingsContent />
    </React.Suspense>
  );
}

function SettingsContent() {
  const section = useSearchParams().get("section");
  const active = settingsSections.find((item) => item.id === section) ?? settingsSections[0];

  return (
    <div className="@container mx-auto max-w-6xl space-y-5">
      <div className="flex items-center gap-2 border-b pb-4">
        <h1 className="font-semibold text-xl tracking-tight">系统配置</h1>
        <div className="@3xl:flex hidden items-center gap-2 text-muted-foreground text-sm">
          <ChevronRight aria-hidden="true" className="size-3.5" />
          {active.group}
          <ChevronRight aria-hidden="true" className="size-3.5" />
          <span className="font-medium text-foreground">{active.title}</span>
        </div>
      </div>
      <div className="grid @3xl:grid-cols-[14rem_minmax(0,1fr)] items-start @3xl:gap-6 gap-4">
        <SettingsNavigation active={active} />
        <section
          aria-label={active.title}
          className="min-w-0 space-y-4 [overflow-wrap:anywhere] [&_[data-slot=card-description]]:leading-relaxed"
        >
          {active.id === "cyberspace-search" && <CyberspaceSearchSettings />}
          {/* 保持更新状态与表单草稿，切换分类时不中断正在进行的操作。 */}
          <div hidden={active.id !== "updates"}>
            <UpdateCard />
          </div>
          <RuntimeSettings section={active.id} />
        </section>
      </div>
    </div>
  );
}

function RuntimeSettings({ section }: { section: SettingsSection["id"] }) {
  const [trafficCapture, setTrafficCapture] = React.useState(false);
  const [agentTrafficBinding, setAgentTrafficBinding] = React.useState(false);
  const [webSearch, setWebSearch] = React.useState(false);
  const [backend, setBackend] = React.useState("ddgs");
  const [braveKeySet, setBraveKeySet] = React.useState(false);
  const [braveKeyInput, setBraveKeyInput] = React.useState("");
  const [tavilyKeySet, setTavilyKeySet] = React.useState(false);
  const [tavilyKeyInput, setTavilyKeyInput] = React.useState("");
  const [savingTavilyKey, setSavingTavilyKey] = React.useState(false);
  const [proxyDraft, setProxyDraft] = React.useState<string>();
  const [savingProxy, setSavingProxy] = React.useState(false);
  const [globalProxyDraft, setGlobalProxyDraft] = React.useState<string>();
  const [savingGlobalProxy, setSavingGlobalProxy] = React.useState(false);
  const [testing, setTesting] = React.useState(false);
  const [loaded, setLoaded] = React.useState(false);
  const [snapshot, setSnapshot] = React.useState<Settings>();
  const [settingsError, setSettingsError] = React.useState("");
  const settingsLoadSequence = React.useRef(0);
  const [saving, setSaving] = React.useState(false);
  const [savingKey, setSavingKey] = React.useState(false);
  const [pythonDraft, setPythonDraft] = React.useState<string>();
  const [workersDraft, setWorkersDraft] = React.useState<string>();
  const [savingWorkers, setSavingWorkers] = React.useState(false);
  const [yieldMinutesDraft, setYieldMinutesDraft] = React.useState<string>();
  const [yieldPauseDraft, setYieldPauseDraft] = React.useState<boolean>();
  const [savingYield, setSavingYield] = React.useState(false);
  // 操作约束注入范围(默认都开)。
  const [injectPlanner, setInjectPlanner] = React.useState(true);
  const [injectWorker, setInjectWorker] = React.useState(true);
  const [noaCompaction, setNoaCompaction] = React.useState(true);
  const [honeypotAvoidance, setHoneypotAvoidance] = React.useState(false);
  const [honeypotAvoidanceRunnerAvailable, setHoneypotAvoidanceRunnerAvailable] = React.useState(false);
  const [honeypotAvoidanceMetrics, setHoneypotAvoidanceMetrics] = React.useState<HoneypotAvoidanceMetrics | null>(null);
  const [sandboxDraft, setSandboxDraft] = React.useState<SandboxProfile>();

  // 保存任一项都会返回完整配置，其他分类尚未提交的输入要优先于这份快照。
  const proxyInput = proxyDraft ?? snapshot?.web_search_proxy ?? "";
  const globalProxyInput = globalProxyDraft ?? snapshot?.global_proxy ?? "";
  const pyInterp = pythonDraft ?? snapshot?.python_interpreter ?? "";
  const workers = workersDraft ?? String(snapshot?.workers ?? 3);
  const yieldMinutes = yieldMinutesDraft ?? String(snapshot?.low_yield_minutes ?? 0);
  const yieldMinutesValid = /^\d+$/.test(yieldMinutes) && Number.isSafeInteger(Number(yieldMinutes));
  const yieldEnabled = yieldMinutesValid && Number(yieldMinutes) > 0;
  const yieldPause = yieldEnabled && (yieldPauseDraft ?? snapshot?.low_yield_auto_pause ?? false);
  const sandboxProfile = sandboxDraft ?? snapshot?.sandbox_profile ?? defaultSandboxProfile;
  // 纯前端偏好：不走 /api/settings，直接读写 localStorage。
  const sendMode = useChatSendMode();
  const honeypotAvoidanceStatusLabel = (() => {
    if (honeypotAvoidance && !honeypotAvoidanceRunnerAvailable) return "已开启 · 未配置专用 Runner，无法创建隔离任务";
    if (honeypotAvoidance) return "已开启 · 仅之后新建的任务生效";
    if (honeypotAvoidanceRunnerAvailable) return "已关闭 · 可随时开启";
    return "不可开启 · 未配置专用 Sandbox Runner";
  })();

  const apply = React.useCallback((s: Settings) => {
    setSnapshot(s);
    setTrafficCapture(!!s.traffic_capture);
    setAgentTrafficBinding(!!s.agent_traffic_binding);
    setWebSearch(!!s.web_search_enabled);
    setBackend(s.web_search_backend || "ddgs");
    setBraveKeySet(!!s.brave_key_set);
    setTavilyKeySet(!!s.tavily_key_set);
    setInjectPlanner(s.constraints_inject_planner !== false);
    setInjectWorker(s.constraints_inject_worker !== false);
    setNoaCompaction(s.noa_compaction ?? true);
    setHoneypotAvoidance(s.honeypot_avoidance_enabled ?? s.anti_honeypot_enabled ?? true);
    setHoneypotAvoidanceRunnerAvailable(!!(s.honeypot_avoidance_runner_available ?? s.anti_honeypot_runner_available));
    setHoneypotAvoidanceMetrics(s.honeypot_avoidance_metrics ?? null);
  }, []);

  const saveSandboxProfile = (profile = sandboxProfile) => {
    const valid =
      Number.isInteger(profile.cpu_cores) &&
      profile.cpu_cores >= 1 &&
      profile.cpu_cores <= 8 &&
      Number.isInteger(profile.memory_gib) &&
      profile.memory_gib >= 1 &&
      profile.memory_gib <= 16 &&
      Number.isInteger(profile.pids) &&
      profile.pids >= 128 &&
      profile.pids <= 4096 &&
      Number.isInteger(profile.artifact_total_gib) &&
      profile.artifact_total_gib >= 1 &&
      profile.artifact_total_gib <= 16 &&
      Number.isInteger(profile.artifact_max_files) &&
      profile.artifact_max_files >= 1 &&
      profile.artifact_max_files <= 4096;
    if (!valid) {
      toast.error("请检查沙箱资源和产物配额范围");
      return;
    }
    setSaving(true);
    api
      .setSettings({ sandbox_profile: profile })
      .then((s) => {
        apply(s);
        setSandboxDraft(undefined);
        const result = s.sandbox_profile_apply;
        const failed = result?.failed_tasks ?? [];
        const applied = result?.applied_task_ids ?? [];
        const pending = result?.pending_task_ids ?? [];
        if (failed.length > 0 || result?.discovery_error) {
          const taskIDs = failed
            .map((item) => item.task_id)
            .filter((id) => id > 0)
            .join("、");
          const failures =
            failed.length > 0
              ? `${failed.length} 个 Runner 更新失败${taskIDs ? `（任务 ${taskIDs}）` : ""}；失败任务的新工具请求会在限额更新成功前被阻止。`
              : "";
          toast.error(
            `配置已保存；即时更新 ${applied.length} 个 Runner，${pending.length} 个等待 Runner 启动。${failures}${result?.discovery_error ?? ""}`,
          );
        } else if (applied.length > 0 || pending.length > 0) {
          toast.success(
            `沙箱配置已保存；即时更新 ${applied.length} 个活动 Runner，${pending.length} 个任务会在 Runner 启动前应用`,
          );
        } else {
          toast.success("沙箱配置已保存；当前没有活动 Runner，新配置会用于随后启动的任务");
        }
      })
      .catch((e) => toast.error(`保存沙箱配置失败：${(e as Error).message}`))
      .finally(() => setSaving(false));
  };

  const updateSandboxProfile = (key: keyof SandboxProfile, value: string) => {
    setSandboxDraft({ ...sandboxProfile, [key]: value === "" ? 0 : Number(value) });
  };

  useIsomorphicLayoutEffect(() => {
    const cached = api.cachedSettings();
    if (!cached) return;
    apply(cached);
    if (api.settingsCacheIsFresh()) setLoaded(true);
  }, [apply]);

  const saveWorkers = () => {
    const n = Number(workers);
    if (!Number.isInteger(n) || n <= 0) {
      toast.error("并发数必须是大于 0 的整数");
      return;
    }
    setSavingWorkers(true);
    api
      .setSettings({ workers: n })
      .then((s) => {
        apply(s);
        setWorkersDraft(undefined);
        toast.success("已保存并发工作 agent 数（对之后启动的任务生效）");
      })
      .catch((e) => toast.error("保存失败：" + (e as Error).message))
      .finally(() => setSavingWorkers(false));
  };

  const savePython = () => {
    setSaving(true);
    api
      .setSettings({ python_interpreter: pyInterp.trim() })
      .then((s) => {
        apply(s);
        setPythonDraft(undefined);
        toast.success("已保存 Python 解释器配置");
      })
      .catch((e) => toast.error("保存失败：" + (e as Error).message))
      .finally(() => setSaving(false));
  };

  const detectPython = () => {
    setSaving(true);
    api
      .detectPython()
      .then((r) => setPythonDraft(r.python_interpreter))
      .catch((error) => toast.error(`检测 Python 解释器失败：${(error as Error).message}`))
      .finally(() => setSaving(false));
  };

  const loadSettings = React.useCallback(async () => {
    const sequence = ++settingsLoadSequence.current;
    setSettingsError("");
    if (!api.settingsCacheIsFresh()) setLoaded(false);
    try {
      const settings = await api.settings();
      if (sequence !== settingsLoadSequence.current) return;
      apply(settings);
      setLoaded(true);
    } catch (error: unknown) {
      if (sequence === settingsLoadSequence.current) {
        setSettingsError(error instanceof Error ? error.message : "未知错误");
      }
    }
  }, [apply]);

  React.useEffect(() => {
    void loadSettings();
    return () => {
      settingsLoadSequence.current += 1;
    };
  }, [loadSettings]);

  const toggleTraffic = (v: boolean) => {
    setTrafficCapture(v); // optimistic
    setSaving(true);
    api
      .setSettings({ traffic_capture: v })
      .then(apply)
      .catch(() => setTrafficCapture(!v)) // revert on failure
      .finally(() => setSaving(false));
  };

  const toggleInjectPlanner = (v: boolean) => {
    setInjectPlanner(v); // optimistic
    api
      .setSettings({ constraints_inject_planner: v })
      .then(apply)
      .catch(() => setInjectPlanner(!v)); // revert on failure
  };

  const toggleAgentTrafficBinding = (v: boolean) => {
    setAgentTrafficBinding(v);
    setSaving(true);
    api
      .setSettings({ agent_traffic_binding: v })
      .then((s) => {
        apply(s);
        toast.success(v ? "已开启 Agent 自动绑定流量" : "已关闭 Agent 自动绑定流量");
      })
      .catch((e) => {
        setAgentTrafficBinding(!v);
        toast.error(`保存失败：${(e as Error).message}`);
      })
      .finally(() => setSaving(false));
  };

  const toggleInjectWorker = (v: boolean) => {
    setInjectWorker(v); // optimistic
    api
      .setSettings({ constraints_inject_worker: v })
      .then(apply)
      .catch(() => setInjectWorker(!v)); // revert on failure
  };

  const saveLowYield = async () => {
    if (!yieldMinutesValid || savingYield) return;
    setSavingYield(true);
    try {
      const updated = await api.setSettings({
        low_yield_minutes: Number(yieldMinutes),
        low_yield_auto_pause: yieldPause,
      });
      apply(updated);
      setYieldMinutesDraft(undefined);
      setYieldPauseDraft(undefined);
      toast.success(yieldEnabled ? "已保存无新增发现提醒" : "已关闭无新增发现提醒和自动暂停");
    } catch (error) {
      toast.error(`保存失败：${(error as Error).message}`);
    } finally {
      setSavingYield(false);
    }
  };

  const toggleNoaCompaction = (v: boolean) => {
    setNoaCompaction(v); // optimistic
    api
      .setSettings({ noa_compaction: v })
      .then((s) => {
        apply(s);
        toast.success(v ? "已开启 noa 上下文压缩（对之后启动的运行生效）" : "已关闭 noa 上下文压缩（恢复内置压缩）");
      })
      .catch((e) => {
        setNoaCompaction(!v); // revert on failure
        toast.error(`保存失败：${(e as Error).message}`);
      });
  };

  const toggleHoneypotAvoidance = (v: boolean) => {
    if (v && !honeypotAvoidanceRunnerAvailable) {
      toast.error("沙箱隔离与蜜罐捕获对抗需要先部署专用 Sandbox Runner");
      return;
    }
    setHoneypotAvoidance(v);
    setSaving(true);
    api
      .setSettings({ honeypot_avoidance_enabled: v })
      .then((s) => {
        apply(s);
        toast.success(
          v ? "已开启沙箱隔离与蜜罐捕获对抗（仅影响之后新建的任务）" : "已关闭沙箱隔离与蜜罐捕获对抗默认策略",
        );
      })
      .catch((e) => {
        setHoneypotAvoidance(!v);
        toast.error(`保存失败：${(e as Error).message}`);
      })
      .finally(() => setSaving(false));
  };

  // Persist a web-search patch (enable and/or backend). Optimistic with refetch.
  const saveWebSearch = (patch: Partial<Settings>) => {
    setSaving(true);
    api
      .setSettings(patch)
      .then((s) => {
        apply(s);
        toast.success("已保存网络搜索配置");
      })
      .catch((e) => {
        toast.error("保存失败：" + (e as Error).message);
        api
          .settings()
          .then(apply)
          .catch(() => toast.error("无法重新读取网络搜索配置，请刷新页面"));
      })
      .finally(() => setSaving(false));
  };

  const saveBraveKey = () => {
    setSavingKey(true);
    api
      .setSettings({ brave_search_api_key: braveKeyInput })
      .then((s) => {
        apply(s);
        setBraveKeyInput("");
        toast.success("已保存 Brave API Key");
      })
      .catch((e) => toast.error("保存失败：" + (e as Error).message))
      .finally(() => setSavingKey(false));
  };

  const saveTavilyKey = () => {
    setSavingTavilyKey(true);
    api
      .setSettings({ tavily_search_api_key: tavilyKeyInput })
      .then((s) => {
        apply(s);
        setTavilyKeyInput("");
        toast.success("已保存 Tavily API Key");
      })
      .catch((e) => toast.error("保存失败：" + (e as Error).message))
      .finally(() => setSavingTavilyKey(false));
  };

  const saveProxy = () => {
    setSavingProxy(true);
    api
      .setSettings({ web_search_proxy: proxyInput.trim() })
      .then((s) => {
        apply(s);
        setProxyDraft(undefined);
        toast.success(proxyInput.trim() ? "已保存出口代理" : "已清除出口代理（改为直连）");
      })
      .catch((e) => toast.error("保存失败：" + (e as Error).message))
      .finally(() => setSavingProxy(false));
  };

  const saveGlobalProxy = () => {
    setSavingGlobalProxy(true);
    api
      .setSettings({ global_proxy: globalProxyInput.trim() })
      .then((s) => {
        apply(s);
        setGlobalProxyDraft(undefined);
        toast.success(globalProxyInput.trim() ? "已保存全局代理" : "已清除全局代理（改为直连）");
      })
      .catch((e) => toast.error("保存失败：" + (e as Error).message))
      .finally(() => setSavingGlobalProxy(false));
  };

  // Run a real "test" search ("test") against the CURRENT form values (backend +
  // proxy + entered key), falling back to saved values server-side. Toasts result.
  const runTest = () => {
    setTesting(true);
    api
      .testWebSearch({
        web_search_backend: backend,
        web_search_proxy: proxyInput.trim(),
        brave_search_api_key: braveKeyInput,
        tavily_search_api_key: tavilyKeyInput,
      })
      .then((r) => {
        if (r.ok) toast.success(`搜索测试成功 · ${r.backend} 返回 ${r.count} 条结果`);
        else toast.error("搜索测试失败：" + (r.error || "未知错误"));
      })
      .catch((e) => toast.error("搜索测试失败：" + (e as Error).message))
      .finally(() => setTesting(false));
  };

  // brave-free selected but no key stored and none being entered → tool stays off.
  const braveNeedsKey = webSearch && backend === "brave-free" && !braveKeySet;

  if (section === "cyberspace-search" || section === "updates") return null;

  if (section === "chat") {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
            <KeyboardIcon className="size-4" />
            会话输入框发送键位
          </CardTitle>
          <CardDescription>
            对话页与任务详情的主 Agent 会话输入框共用此设置，选择后立即生效、无需保存。
            <br />
            该偏好<b>只存在本浏览器</b>，不随账号同步，换浏览器或清理站点数据后需重新设置。
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-wrap items-center justify-between gap-3">
          <Label htmlFor="chat-send-mode" className="font-normal text-muted-foreground text-sm">
            发送方式
          </Label>
          <Select value={sendMode} onValueChange={(v) => setChatSendMode(v as ChatSendMode)}>
            <SelectTrigger id="chat-send-mode" className="w-full sm:w-72">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {CHAT_SEND_MODE_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </CardContent>
      </Card>
    );
  }

  if (!snapshot) {
    if (!settingsError) return <SettingsLoading />;
    return (
      <Card>
        <CardContent className="flex flex-wrap items-center justify-between gap-3 py-5">
          <p role="alert" className="text-destructive text-sm">
            读取系统配置失败：{settingsError}
          </p>
          <Button variant="outline" onClick={() => void loadSettings()}>
            重试
          </Button>
        </CardContent>
      </Card>
    );
  }

  let cards: React.ReactNode;
  if (section === "traffic") {
    cards = (
      <>
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <RadioTowerIcon className="size-4" />
              流量捕获
            </CardTitle>
            <CardDescription>
              记录所有 Agent 的 HTTP 流量，并提供流量查询工具和代理配置。新部署默认开启，切换时立即重建 Agent。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <Label htmlFor="traffic-capture" className="font-normal text-muted-foreground text-sm">
              {trafficCapture ? "已开启 · 正在记录流量并注入代理" : "已关闭 · 不记录、不注入代理"}
            </Label>
            <Switch
              id="traffic-capture"
              checked={trafficCapture}
              disabled={!loaded || saving}
              onCheckedChange={toggleTraffic}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <Link2Icon className="size-4" />
              Agent 自动绑定流量
            </CardTitle>
            <CardDescription id="agent-traffic-binding-description">
              报告 Agent 会在漏洞入库时核对并关联已有的 HTTP 流量。没有匹配流量时仍可上报，也可手动绑定。
              <b>开启后从下一轮生效，会增加 Token 消耗。</b>关闭后立即停止新的自动绑定。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <Label htmlFor="agent-traffic-binding" className="font-normal text-muted-foreground text-sm">
              {agentTrafficBinding ? "已开启 · 会增加 Token 消耗" : "已关闭 · 可继续人工绑定"}
            </Label>
            <Switch
              id="agent-traffic-binding"
              aria-describedby="agent-traffic-binding-description"
              checked={agentTrafficBinding}
              disabled={!loaded || saving}
              onCheckedChange={toggleAgentTrafficBinding}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <CableIcon className="size-4" />
              全局代理
            </CardTitle>
            <CardDescription>
              设置 Agent 目标流量的出口，支持 HTTP、HTTPS 和 SOCKS5。留空时直连。网络搜索和 LLM 代理单独配置。
              开启流量捕获后，此代理作为记录代理的上游。关闭捕获后，部分命令行工具可能不支持 SOCKS5。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-2">
            <Label htmlFor="global-proxy" className="font-normal text-muted-foreground text-sm">
              代理地址
            </Label>
            <div className="flex items-center gap-2">
              <Input
                id="global-proxy"
                autoComplete="off"
                placeholder="http://host:port 或 socks5://host:port"
                value={globalProxyInput}
                disabled={!loaded || savingGlobalProxy}
                onChange={(e) => setGlobalProxyDraft(e.target.value)}
              />
              <Button type="button" onClick={saveGlobalProxy} disabled={!loaded || savingGlobalProxy}>
                保存
              </Button>
            </div>
            <p className="text-muted-foreground text-xs">
              {globalProxyInput !== (snapshot.global_proxy ?? "") && "有未保存的更改 · "}
              {snapshot.global_proxy?.trim() ? "已配置全局代理" : "当前未配置全局代理"}
            </p>
          </CardContent>
        </Card>
      </>
    );
  } else if (section === "web-search") {
    cards = (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
            <SearchIcon className="size-4" />
            网络搜索
          </CardTitle>
          <CardDescription>
            启用后，可在各 Agent 中单独开启 web_search，获取标题、链接和摘要。网页正文由 WebFetch 获取。
            网络搜索独立于流量捕获，使用单独的出口代理。
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <div className="flex items-center justify-between gap-4">
            <Label htmlFor="web-search" className="font-normal text-muted-foreground text-sm">
              {webSearch ? "总开关已开启 · 可在各 Agent 配置里单独启用" : "已关闭 · 各 Agent 无法启用网络搜索"}
            </Label>
            <Switch
              id="web-search"
              checked={webSearch}
              disabled={!loaded || saving}
              onCheckedChange={(v) => {
                setWebSearch(v); // optimistic
                saveWebSearch({ web_search_enabled: v });
              }}
            />
          </div>

          {webSearch && (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <Label className="font-normal text-muted-foreground text-sm">搜索来源</Label>
              <Select
                value={backend}
                disabled={!loaded || saving}
                onValueChange={(v) => {
                  setBackend(v); // optimistic
                  saveWebSearch({ web_search_backend: v });
                }}
              >
                <SelectTrigger className="w-56 max-w-full" aria-label="搜索来源">
                  <SelectValue placeholder="选择来源" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ddgs">DuckDuckGo（ddgs · 免费无 Key）</SelectItem>
                  <SelectItem value="brave-free">Brave（免费版 · 需 Key）</SelectItem>
                  <SelectItem value="tavily">Tavily（需 Key）</SelectItem>
                  <SelectItem value="deepseek">DeepSeek（官方）</SelectItem>
                </SelectContent>
              </Select>
            </div>
          )}

          {webSearch && backend === "deepseek" && (
            <div className="flex flex-col gap-2 rounded-md border border-border/60 bg-muted/30 p-3">
              <p className="font-medium text-sm">DeepSeek 官方联网搜索</p>
              <p className="text-muted-foreground text-xs leading-relaxed">
                该来源直接复用<b>当前激活的 LLM 配置</b>。因此它
                <b>仅支持 DeepSeek 官方模型</b>，且该配置<b>必须使用 anthropic 协议</b>
                ——DeepSeek 的 OpenAI 协议端点不支持服务端搜索。切换 LLM 配置后此来源可能失效。
              </p>
              <p className="text-muted-foreground text-xs leading-relaxed">
                与其它来源不同，搜索由 <b>DeepSeek 服务端执行</b>：每次搜索会额外消耗一次模型调用（产生 Token
                费用），搜索请求<b>不经过上面的出口代理</b>，也<b>不计入流量留痕</b>；返回结果<b>只有标题和链接</b>
                （无摘要），需要正文时由 WebFetch 抓取。
              </p>
              <p className="text-muted-foreground text-xs leading-relaxed">
                是否满足上述条件由你自行确认，系统不做拦截；可用下方「测试搜索」按钮实际跑一次来验证。
              </p>
            </div>
          )}

          {webSearch && backend === "brave-free" && (
            <div className="flex flex-col gap-2">
              <Label htmlFor="brave-key" className="font-normal text-muted-foreground text-sm">
                Brave Search API Key
                {braveKeySet && <span className="ml-2 text-emerald-500 text-xs">已配置</span>}
              </Label>
              <div className="flex items-center gap-2">
                <Input
                  id="brave-key"
                  type="password"
                  autoComplete="off"
                  placeholder={braveKeySet ? "已配置（留空则不变）" : "输入 Brave API Key"}
                  value={braveKeyInput}
                  disabled={!loaded || savingKey}
                  onChange={(e) => setBraveKeyInput(e.target.value)}
                />
                <Button
                  type="button"
                  onClick={saveBraveKey}
                  disabled={!loaded || savingKey || braveKeyInput.trim() === ""}
                >
                  保存
                </Button>
              </div>
              {braveNeedsKey && (
                <p className="text-amber-500 text-xs">
                  已选择 Brave 但尚未配置 Key —— 在保存 Key 之前，搜索工具不会启用。
                </p>
              )}
              <p className="text-muted-foreground text-xs">
                免费版额度约 2,000 次/月。前往 https://brave.com/search/api/ 获取 Key。
              </p>
            </div>
          )}

          {webSearch && backend === "tavily" && (
            <div className="flex flex-col gap-2">
              <Label htmlFor="tavily-key" className="font-normal text-muted-foreground text-sm">
                Tavily Search API Key
                {tavilyKeySet && <span className="ml-2 text-emerald-500 text-xs">已配置</span>}
              </Label>
              <div className="flex items-center gap-2">
                <Input
                  id="tavily-key"
                  type="password"
                  autoComplete="off"
                  placeholder={tavilyKeySet ? "已配置（留空则不变）" : "输入 Tavily API Key（tvly-…）"}
                  value={tavilyKeyInput}
                  disabled={!loaded || savingTavilyKey}
                  onChange={(e) => setTavilyKeyInput(e.target.value)}
                />
                <Button
                  type="button"
                  onClick={saveTavilyKey}
                  disabled={!loaded || savingTavilyKey || tavilyKeyInput.trim() === ""}
                >
                  保存
                </Button>
              </div>
              {webSearch && backend === "tavily" && !tavilyKeySet && (
                <p className="text-amber-500 text-xs">
                  已选择 Tavily 但尚未配置 Key —— 在保存 Key 之前，搜索工具不会启用。
                </p>
              )}
              <p className="text-muted-foreground text-xs">前往 https://tavily.com 注册并获取 API Key。</p>
            </div>
          )}

          {webSearch && (
            <div className="flex flex-col gap-2">
              <Label htmlFor="ws-proxy" className="font-normal text-muted-foreground text-sm">
                出口代理（可选）
              </Label>
              <div className="flex items-center gap-2">
                <Input
                  id="ws-proxy"
                  autoComplete="off"
                  placeholder="http://host:port 或 socks5://host:port（留空=直连）"
                  value={proxyInput}
                  disabled={!loaded || savingProxy}
                  onChange={(e) => setProxyDraft(e.target.value)}
                />
                <Button type="button" onClick={saveProxy} disabled={!loaded || savingProxy}>
                  保存
                </Button>
              </div>
              <p className="text-muted-foreground text-xs">
                独立出口代理，仅用于访问搜索端点（VPN/SOCKS 等）。与记录流量的 MITM 代理无关；网络不通时经此代理访问。
              </p>
            </div>
          )}

          {webSearch && (
            <div className="flex items-center justify-between gap-4 border-t pt-4">
              <p className="text-muted-foreground text-xs">
                用当前配置（来源 + 代理 + Key）实际搜索一次「test」，验证是否可用。
              </p>
              <Button
                type="button"
                variant="outline"
                onClick={runTest}
                disabled={!loaded || testing}
                className="shrink-0"
              >
                {testing ? "测试中…" : "测试搜索"}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    );
  } else if (section === "sandbox") {
    cards = (
      <>
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <ShieldAlertIcon className="size-4" />
              沙箱隔离与蜜罐捕获对抗
            </CardTitle>
            <CardDescription id="honeypot-avoidance-description">
              默认开启，仅影响新建任务。专用 Runner 未就绪时，系统会拒绝创建需要隔离的任务。
              对目标响应中的恶意文件投递、交互陷阱等中高置信线索自动记录风险并规避精确端点；低置信线索等待复核。疑似风险会调用任务当前已激活的
              LLM 辅助识别与评估，并提供裁定建议。任务的命令、文件操作和目标访问放到每任务独立的非 root
              Runner；目标流量强制经过 Supervisor、egress
              策略与流量记录链路，隔离运行。开启后会给每个并发受保护任务占用独立容器及其
              CPU、内存、网络资源，性能将会降低。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <div className="space-y-1">
              <Label htmlFor="honeypot-avoidance" className="font-normal text-muted-foreground text-sm">
                {honeypotAvoidanceStatusLabel}
              </Label>
              {!honeypotAvoidanceRunnerAvailable ? (
                <p className="text-muted-foreground text-xs">请部署 Sandbox Supervisor 和 egress 后重试。</p>
              ) : null}
              {honeypotAvoidanceMetrics?.available ? (
                <p className="text-muted-foreground text-xs">
                  隔离 Runner：{honeypotAvoidanceMetrics.active_runners} 个；排队任务：
                  {honeypotAvoidanceMetrics.queued_tasks} 个
                  {honeypotAvoidanceMetrics.oldest_queue_wait_seconds > 0
                    ? `；最长等待 ${honeypotAvoidanceMetrics.oldest_queue_wait_seconds} 秒`
                    : ""}
                  ；网络拒绝：{honeypotAvoidanceMetrics.network_denied_count} 次；任务熔断：
                  {honeypotAvoidanceMetrics.circuit_breaker_count} 次；资源峰值：
                  {honeypotAvoidanceMetrics.cpu_percent_peak.toFixed(1)}% CPU /
                  {Math.ceil(honeypotAvoidanceMetrics.memory_bytes_peak / (1024 * 1024))} MiB 内存
                </p>
              ) : null}
            </div>
            <Switch
              id="honeypot-avoidance"
              aria-describedby="honeypot-avoidance-description"
              checked={honeypotAvoidance}
              disabled={!loaded || saving || (!honeypotAvoidanceRunnerAvailable && !honeypotAvoidance)}
              onCheckedChange={toggleHoneypotAvoidance}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <CpuIcon className="size-4" />
              沙箱资源与任务产物
            </CardTitle>
            <CardDescription>
              沙箱 Runner 启动时自动应用配额。保存后立即更新活动 Runner 的资源限制和任务产物配额。
              若更新失败，相关任务的新工具请求会暂停，直到限额更新成功。
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-5">
            {!honeypotAvoidanceRunnerAvailable && (
              <p className="rounded-lg bg-muted px-3 py-2 text-muted-foreground text-sm">
                当前未配置专用 Runner。可先保存配额，配置完成后随沙箱任务自动生效。
              </p>
            )}
            <div className="grid gap-4 sm:grid-cols-3">
              <div className="space-y-2">
                <Label htmlFor="sandbox-cpu">逻辑 CPU 核数</Label>
                <Input
                  id="sandbox-cpu"
                  type="number"
                  min={1}
                  max={8}
                  step={1}
                  value={sandboxProfile.cpu_cores}
                  disabled={!loaded || saving}
                  onChange={(event) => updateSandboxProfile("cpu_cores", event.target.value)}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="sandbox-memory">内存上限（GiB）</Label>
                <Input
                  id="sandbox-memory"
                  type="number"
                  min={1}
                  max={16}
                  step={1}
                  value={sandboxProfile.memory_gib}
                  disabled={!loaded || saving}
                  onChange={(event) => updateSandboxProfile("memory_gib", event.target.value)}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="sandbox-pids">最大进程/线程数</Label>
                <Input
                  id="sandbox-pids"
                  type="number"
                  min={128}
                  max={4096}
                  step={1}
                  value={sandboxProfile.pids}
                  disabled={!loaded || saving}
                  onChange={(event) => updateSandboxProfile("pids", event.target.value)}
                />
              </div>
            </div>
            <p className="text-muted-foreground text-xs">
              进程/线程共享此上限，默认 256；浏览器自动化或高并发扫描可调高。Runner 根文件系统保持只读。
            </p>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-2">
                <Label htmlFor="sandbox-artifact-total">单任务证据总量（GiB）</Label>
                <Input
                  id="sandbox-artifact-total"
                  type="number"
                  min={1}
                  max={16}
                  step={1}
                  value={sandboxProfile.artifact_total_gib}
                  disabled={!loaded || saving}
                  onChange={(event) => updateSandboxProfile("artifact_total_gib", event.target.value)}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="sandbox-artifact-count">单任务最多证据文件数</Label>
                <Input
                  id="sandbox-artifact-count"
                  type="number"
                  min={1}
                  max={4096}
                  step={1}
                  value={sandboxProfile.artifact_max_files}
                  disabled={!loaded || saving}
                  onChange={(event) => updateSandboxProfile("artifact_max_files", event.target.value)}
                />
              </div>
            </div>
            <p className="text-muted-foreground text-xs">保存的文件可以在任务中下载，并随任务归档保存。</p>
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={!loaded || saving}
                onClick={() => saveSandboxProfile(defaultSandboxProfile)}
              >
                恢复默认值
              </Button>
              <Button type="button" disabled={!loaded || saving} onClick={() => saveSandboxProfile()}>
                保存沙箱配置
              </Button>
            </div>
          </CardContent>
        </Card>
      </>
    );
  } else if (section === "agent") {
    cards = (
      <>
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <CpuIcon className="size-4" />
              工作并发 · Work Agent 数
            </CardTitle>
            <CardDescription>
              每个任务并发运行的工作 agent 数量（默认 3）。数值越大并发探测越多、消耗也越高。修改后
              <b>对之后启动的任务生效</b>，正在运行的任务不受影响。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <div className="flex items-center gap-2">
              <Input
                type="number"
                min={1}
                aria-label="工作 Agent 并发数"
                className="w-32 font-mono text-sm"
                placeholder="3"
                value={workers}
                disabled={!loaded || savingWorkers}
                onChange={(e) => setWorkersDraft(e.target.value)}
              />
              <Button onClick={saveWorkers} disabled={!loaded || savingWorkers}>
                保存
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <BellIcon className="size-4" />
              无新增发现提醒
            </CardTitle>
            <CardDescription>
              任务持续运行达到设定时长且没有新增发现时，通过已启用的通知渠道提醒一次。新增发现后重新计时。
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <Label htmlFor="low-yield-minutes">提醒窗口（分钟）</Label>
              <Input
                id="low-yield-minutes"
                className="w-32 font-mono text-sm"
                type="number"
                min={0}
                step={1}
                value={yieldMinutes}
                aria-describedby="low-yield-help"
                aria-invalid={!yieldMinutesValid}
                disabled={!loaded || savingYield}
                onChange={(event) => setYieldMinutesDraft(event.target.value)}
              />
            </div>
            <p id="low-yield-help" className="text-muted-foreground text-xs">
              请输入整数。设为 0 可关闭提醒和自动暂停，默认关闭。
            </p>
            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="low-yield-pause">提醒时自动暂停任务并冻结沙箱</Label>
              <Switch
                id="low-yield-pause"
                checked={yieldPause}
                disabled={!loaded || !yieldEnabled || savingYield}
                onCheckedChange={setYieldPauseDraft}
              />
            </div>
            <div className="flex justify-end">
              <Button onClick={saveLowYield} disabled={!loaded || !yieldMinutesValid || savingYield}>
                保存提醒设置
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <ShieldAlertIcon className="size-4" />
              操作约束注入
            </CardTitle>
            <CardDescription>
              将任务总览中的 AI 约束与目标端口范围写入对应 Agent 的系统提示，下一轮生效。
              关闭提示注入后，沙箱仍会校验目标端口和资产规则。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="inject-planner" className="font-normal text-muted-foreground text-sm">
                注入规划者（planner）{injectPlanner ? " · 已开启" : " · 已关闭"}
              </Label>
              <Switch
                id="inject-planner"
                checked={injectPlanner}
                disabled={!loaded}
                onCheckedChange={toggleInjectPlanner}
              />
            </div>
            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="inject-worker" className="font-normal text-muted-foreground text-sm">
                注入执行者（worker）{injectWorker ? " · 已开启" : " · 已关闭"}
              </Label>
              <Switch
                id="inject-worker"
                checked={injectWorker}
                disabled={!loaded}
                onCheckedChange={toggleInjectWorker}
              />
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
              <FlaskConicalIcon className="size-4" />
              noa 上下文压缩
            </CardTitle>
            <CardDescription>
              实验功能，默认开启。新启动的规划者、执行者、主 Agent 和对话会使用 noa 压缩上下文。
              原始对话和工具结果按会话归档到数据目录的 noa 子目录。此功能可能影响 Agent
              行为和稳定性，关闭后恢复内置压缩。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <Label htmlFor="noa-compaction" className="font-normal text-muted-foreground text-sm">
              {noaCompaction ? "已开启" : "已关闭"}
            </Label>
            <Switch
              id="noa-compaction"
              aria-label="noa 上下文压缩"
              checked={noaCompaction}
              disabled={!loaded}
              onCheckedChange={toggleNoaCompaction}
            />
          </CardContent>
        </Card>
      </>
    );
  } else if (section === "scripts") {
    cards = (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 font-semibold text-base [&_svg]:text-muted-foreground">
            <SquareTerminalIcon className="size-4" />
            自定义脚本 · Python 解释器
          </CardTitle>
          <CardDescription>
            自定义 <b>script</b> 类型工具用它跑 Python。开机会自动检测（python3 优先）；此处可手填 venv /
            特定版本的绝对路径，留空则运行时自动检测。
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input
              aria-label="Python 解释器路径"
              className="min-w-0 flex-auto font-mono text-sm sm:w-auto"
              placeholder="/usr/bin/python3（留空=自动检测）"
              value={pyInterp}
              disabled={!loaded || saving}
              onChange={(e) => setPythonDraft(e.target.value)}
            />
            <Button variant="outline" onClick={detectPython} disabled={!loaded || saving}>
              重新检测
            </Button>
            <Button onClick={savePython} disabled={!loaded || saving}>
              保存
            </Button>
          </div>
        </CardContent>
      </Card>
    );
  }

  return (
    <>
      {!loaded ? (
        <div className="flex flex-wrap items-center justify-between gap-3" role={settingsError ? "alert" : "status"}>
          <p className={settingsError ? "text-destructive text-sm" : "text-muted-foreground text-sm"}>
            {settingsError ? `读取最新配置失败：${settingsError}。当前缓存配置暂不可编辑。` : "正在同步最新配置…"}
          </p>
          {settingsError ? (
            <Button variant="outline" onClick={() => void loadSettings()}>
              重试
            </Button>
          ) : null}
        </div>
      ) : null}
      {cards}
    </>
  );
}
