"use client";

import { useEffect } from "react";

import { useRouter } from "next/navigation";

import { settingsHref } from "@/navigation/settings";

// 静态导出也要兼容旧书签，替换历史记录可避免后退时再次跳转。
export default function LegacyCyberspaceSearchPage() {
  const router = useRouter();
  useEffect(() => {
    router.replace(settingsHref("cyberspace-search"));
  }, [router]);

  return (
    <p role="status" className="text-muted-foreground text-sm">
      正在打开系统配置…
    </p>
  );
}
