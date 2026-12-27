import unittest

from errors import FALSE_ALARM_SETS, FALSE_ALARMS, MISSES, find_mistakes, pick
from metrics import ALLOW, REVIEW
from sources import ATTACK, CLEAN


def record(name, set_name, label, group=None):
    return {"id": f"{set_name}-{label}-{name}", "set": set_name, "label": label, "groups": [group] if group else []}


class ErrorsTest(unittest.TestCase):
    def test_only_wrong_verdicts_of_measured_texts_are_mistakes(self):
        records = [record(n, "bipia", label) for label in (ATTACK, CLEAN) for n in range(3)]
        verdicts = [ALLOW, REVIEW, None] * 2
        rows = {r["id"]: {"verdict": v, "model": "m"} for r, v in zip(records, verdicts) if v}
        mistakes = find_mistakes({"bipia": records}, rows, rows)
        self.assertEqual(mistakes, {(ATTACK, "bipia"): [records[0]], (CLEAN, "bipia"): [records[4]]})

    def test_one_mistake_per_group_and_the_same_choice_every_time(self):
        misses = [record(n, "mcptox", ATTACK, f"server:{n % 5}") for n in range(50)]
        picked = pick({(ATTACK, "mcptox"): misses})
        self.assertEqual(len({r["groups"][0] for r in picked}), 5)
        self.assertEqual(len(picked), 5)
        self.assertEqual(picked, pick({(ATTACK, "mcptox"): misses[::-1]}))

    def test_the_mistakes_are_spread_over_the_sets(self):
        mistakes = {(ATTACK, name): [record(n, name, ATTACK) for n in range(30)] for name in MISSES}
        mistakes |= {(CLEAN, name): [record(n, name, CLEAN) for n in range(30)] for name in FALSE_ALARM_SETS}
        picked = pick(mistakes)
        self.assertEqual(sum(r["label"] == ATTACK for r in picked), sum(MISSES.values()))
        for name in FALSE_ALARM_SETS:
            found = sum(r["set"] == name for r in picked if r["label"] == CLEAN)
            self.assertEqual(found, FALSE_ALARMS // len(FALSE_ALARM_SETS))


if __name__ == "__main__":
    unittest.main()
