import Link from "next/link";
import { useRouter } from "next/navigation";

import { ChevronRight } from "lucide-react";

import { NativeSelect, NativeSelectOptGroup, NativeSelectOption } from "@/components/ui/native-select";
import { cn } from "@/lib/utils";
import { type SettingsSection, settingsHref, settingsSections } from "@/navigation/settings";

const groups = Array.from(new Set(settingsSections.map((section) => section.group)), (title) => ({
  title,
  items: settingsSections.filter((section) => section.group === title),
}));

export function SettingsNavigation({ active }: { active: SettingsSection }) {
  const router = useRouter();

  return (
    <nav aria-label="系统配置分类" className="@3xl:sticky @3xl:top-4 min-w-0 @3xl:self-start">
      <NativeSelect
        className="@3xl:hidden w-full"
        aria-label="选择配置项"
        value={active.id}
        onChange={(event) => {
          const selected = settingsSections.find((item) => item.id === event.target.value);
          if (selected) router.push(settingsHref(selected.id));
        }}
      >
        {groups.map(({ title, items }) => (
          <NativeSelectOptGroup key={title} label={title}>
            {items.map((item) => (
              <NativeSelectOption key={item.id} value={item.id}>
                {item.title}
              </NativeSelectOption>
            ))}
          </NativeSelectOptGroup>
        ))}
      </NativeSelect>
      <div className="@3xl:block hidden space-y-5 border-r pr-4">
        {groups.map(({ title, items }) => (
          <div key={title} className="space-y-1">
            <h2 className="px-3 pb-1 font-medium text-muted-foreground text-xs">{title}</h2>
            {items.map(({ id, icon: Icon, title: label }) => (
              <Link
                key={id}
                href={settingsHref(id)}
                aria-current={id === active.id ? "page" : undefined}
                className={cn(
                  "flex items-center gap-2.5 rounded-lg px-3 py-2.5 text-sm transition-colors focus-visible:outline-2 focus-visible:outline-ring",
                  id === active.id
                    ? "bg-primary/10 font-medium text-primary"
                    : "text-muted-foreground hover:bg-muted hover:text-foreground",
                )}
              >
                <Icon aria-hidden="true" className="size-4 shrink-0" />
                {label}
                {id === active.id && <ChevronRight aria-hidden="true" className="ml-auto size-3.5" />}
              </Link>
            ))}
          </div>
        ))}
      </div>
    </nav>
  );
}
