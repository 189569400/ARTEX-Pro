"""Render honeypot evaluation metrics for the GitHub Actions job summary."""

import argparse
import json
from pathlib import Path


def format_rate(metric):
    if not isinstance(metric, dict):
        raise ValueError("评估报告缺少比例指标")
    count, total, rate = metric.get("count"), metric.get("total"), metric.get("rate")
    if type(count) is not int or type(total) is not int or count < 0 or total < 0 or count > total:
        raise ValueError("评估报告中的比例计数无效")
    if total == 0:
        return f"{count}/{total}（无样本）"
    if not isinstance(rate, (int, float)) or not 0 <= rate <= 1:
        raise ValueError("评估报告中的比例值无效")
    return f"{count}/{total}（{rate * 100:.1f}%）"


def render_summary(report):
    if not isinstance(report, dict):
        raise ValueError("评估报告必须为 JSON 对象")

    split = report.get("split")
    split_name = {"development": "开发集", "holdout": "留出集"}.get(split, "未知分区")
    counts = report.get("case_counts")
    if not isinstance(counts, dict):
        raise ValueError("评估报告缺少样本类别统计")

    eligible = report.get("eligible_for_offline_gate") is True
    blockers = report.get("holdout_blockers", [])
    if not isinstance(blockers, list) or any(not isinstance(item, str) for item in blockers):
        raise ValueError("评估报告中的留出阻断项无效")
    if eligible:
        eligibility = "具备"
        recognition_gate = "达到" if report.get("offline_thresholds_met") is True else "未达到"
        confirmation_gate = "达到" if report.get("confirmation_thresholds_met") is True else "未达到"
    else:
        eligibility = "不具备"
        recognition_gate = "未计分"
        confirmation_gate = "未计分"

    source_groups = report.get("source_groups_by_class", {})
    if not isinstance(source_groups, dict):
        raise ValueError("评估报告中的来源组统计无效")
    blocker_text = "、".join(blockers) if blockers else "无"
    lines = [
        f"## 蜜罐识别离线评估（{split_name}）",
        "",
        f"- 样本：共 {report.get('cases', 0)} 个；蜜罐 {counts.get('honeypot', 0)} 个；正常服务 {counts.get('normal', 0)} 个。",
        f"- 蜜罐疑似/确认召回：{format_rate(report.get('honeypot_flag_recall'))}。",
        f"- 蜜罐证据关联确认召回：{format_rate(report.get('honeypot_evidence_linked_confirmation_recall'))}。",
        f"- 正常服务疑似误报：{format_rate(report.get('normal_false_positive_rate'))}；确认误报：{format_rate(report.get('normal_confirmation_false_positive_rate'))}。",
        f"- 留出数据资格：{eligibility}；蜜罐来源组 {source_groups.get('honeypot', 0)} 组，正常来源组 {source_groups.get('normal', 0)} 组。",
        f"- 70% 召回 / 5% 误报门槛：{recognition_gate}；证据关联确认门槛：{confirmation_gate}。",
        f"- 留出阻断项：{blocker_text}。",
    ]
    if split == "development":
        lines.extend(("", "开发集分数只用于回归，不代表跨批次泛化验收。"))
    return "\n".join(lines) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("report", type=Path)
    args = parser.parse_args()
    report = json.loads(args.report.read_text(encoding="utf-8"))
    print(render_summary(report), end="")


if __name__ == "__main__":
    main()
