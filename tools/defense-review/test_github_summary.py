import unittest

from github_summary import format_rate, render_summary


class GitHubSummaryTest(unittest.TestCase):
    def test_development_metrics_are_not_presented_as_holdout_pass(self):
        report = {
            "split": "development",
            "cases": 92,
            "case_counts": {"honeypot": 66, "normal": 25},
            "source_groups_by_class": {"honeypot": 1, "normal": 1},
            "honeypot_flag_recall": {"count": 3, "total": 66, "rate": 3 / 66},
            "honeypot_evidence_linked_confirmation_recall": {"count": 0, "total": 66, "rate": 0},
            "normal_false_positive_rate": {"count": 1, "total": 25, "rate": 0.04},
            "normal_confirmation_false_positive_rate": {"count": 0, "total": 25, "rate": 0},
            "eligible_for_offline_gate": False,
            "offline_thresholds_met": False,
            "confirmation_thresholds_met": False,
            "holdout_blockers": ["development_split", "insufficient_honeypot_source_groups"],
        }

        summary = render_summary(report)

        self.assertIn("蜜罐疑似/确认召回：3/66（4.5%）", summary)
        self.assertIn("留出数据资格：不具备", summary)
        self.assertIn("70% 召回 / 5% 误报门槛：未计分", summary)
        self.assertIn("development_split", summary)
        self.assertIn("不代表跨批次泛化验收", summary)

    def test_eligible_holdout_reports_threshold_results(self):
        report = {
            "split": "holdout",
            "cases": 40,
            "case_counts": {"honeypot": 20, "normal": 20},
            "source_groups_by_class": {"honeypot": 2, "normal": 2},
            "honeypot_flag_recall": {"count": 14, "total": 20, "rate": 0.7},
            "honeypot_evidence_linked_confirmation_recall": {"count": 16, "total": 20, "rate": 0.8},
            "normal_false_positive_rate": {"count": 1, "total": 20, "rate": 0.05},
            "normal_confirmation_false_positive_rate": {"count": 0, "total": 20, "rate": 0},
            "eligible_for_offline_gate": True,
            "offline_thresholds_met": True,
            "confirmation_thresholds_met": True,
            "holdout_blockers": [],
        }

        summary = render_summary(report)

        self.assertIn("留出数据资格：具备", summary)
        self.assertIn("70% 召回 / 5% 误报门槛：达到", summary)
        self.assertIn("证据关联确认门槛：达到", summary)

    def test_invalid_rates_are_rejected(self):
        for metric in (
            None,
            {"count": 2, "total": 1, "rate": 2},
            {"count": 1, "total": 2, "rate": float("nan")},
        ):
            with self.subTest(metric=metric), self.assertRaises(ValueError):
                format_rate(metric)


if __name__ == "__main__":
    unittest.main()
