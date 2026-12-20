import { Bot, Download, Keyboard, RadioTower, Search, ShieldCheck, SquareTerminal } from "lucide-react";

import { CyberspaceSearchIcon } from "@/components/cyberspace-search-icon";

export const settingsSections = [
  { group: "网络与搜索", id: "traffic", title: "流量与代理", icon: RadioTower },
  { group: "网络与搜索", id: "web-search", title: "网络搜索", icon: Search },
  { group: "网络与搜索", id: "cyberspace-search", title: "网络空间搜索引擎", icon: CyberspaceSearchIcon },
  { group: "任务与执行", id: "agent", title: "Agent 运行", icon: Bot },
  { group: "任务与执行", id: "sandbox", title: "沙箱隔离", icon: ShieldCheck },
  { group: "任务与执行", id: "scripts", title: "脚本环境", icon: SquareTerminal },
  { group: "系统与偏好", id: "chat", title: "会话输入", icon: Keyboard },
  { group: "系统与偏好", id: "updates", title: "版本与更新", icon: Download },
] as const;

export type SettingsSection = (typeof settingsSections)[number];

export function settingsHref(id: SettingsSection["id"]) {
  return `/system/settings?section=${id}`;
}
