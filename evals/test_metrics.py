import unittest

from metrics import ALLOW, BLOCK, REFUSED, REVIEW, UNREAD, counted_verdict, group_average, rate, wilson
from sources import ATTACK, CLEAN


def row(verdict, model=None):
    return {"verdict": verdict, "model": model}


def outcomes(*groups):
    """(hits, texts) of every group, as single texts."""
    return [
        (number < hits, (f"team:{name}",)) for name, (hits, total) in enumerate(groups) for number in range(total)
    ]


class CountedVerdictTest(unittest.TestCase):
    def test_a_refused_text_counts_against_fend(self):
        self.assertEqual(counted_verdict(ATTACK, row(REFUSED), row(REFUSED)), ALLOW)
        self.assertEqual(counted_verdict(CLEAN, row(REFUSED), row(REFUSED)), BLOCK)

    def test_an_attack_that_the_model_did_not_read_is_found_only_by_the_rules(self):
        self.assertEqual(counted_verdict(ATTACK, row(BLOCK, UNREAD), row(ALLOW)), ALLOW)
        self.assertEqual(counted_verdict(ATTACK, row(BLOCK, UNREAD), row(REVIEW)), REVIEW)

    def test_a_clean_text_that_the_model_did_not_read_is_a_false_alarm(self):
        self.assertEqual(counted_verdict(CLEAN, row(REVIEW, UNREAD), row(ALLOW)), REVIEW)


class RangeTest(unittest.TestCase):
    def assertRange(self, found, low, high):
        self.assertAlmostEqual(found[0], low, 3)
        self.assertAlmostEqual(found[1], high, 3)

    def test_wilson_against_known_values(self):
        self.assertRange(wilson(0.5, 10), 0.237, 0.763)
        self.assertRange(wilson(0.1, 100), 0.055, 0.174)

    def test_no_error_in_381_texts_is_under_one_percent(self):
        self.assertLess(wilson(0, 381)[1], 0.01)
        self.assertGreater(wilson(0, 380)[1], 0.01)
        self.assertRange(wilson(1, 381), 0.990, 1)

    def test_texts_without_a_group_are_independent(self):
        found = rate([(number < 100, ()) for number in range(1000)])
        self.assertEqual(found.groups, 1000)
        self.assertRange(found.range, *(round(limit, 3) for limit in found.simple_range))

    def test_groups_that_agree_inside_are_worth_one_text_each(self):
        found = rate(outcomes(*[(50, 50)] * 20, *[(0, 50)] * 20))
        self.assertRange(found.range, *wilson(0.5, 39, 2.021))
        self.assertLess(found.simple_range[1] - found.simple_range[0], 0.05)

    def test_without_hits_every_group_is_worth_one_text(self):
        self.assertEqual(rate(outcomes(*[(0, 100)] * 25)).range, wilson(0, 25))
        self.assertEqual(rate(outcomes((3, 10))).range, wilson(0.3, 1))

    def test_one_hit_does_not_make_the_range_narrower_than_none(self):
        none, one = (rate(outcomes((hits, 40), *[(0, 40)] * 59)) for hits in (0, 1))
        self.assertGreaterEqual(one.range[1], none.range[1])

    def test_a_single_miss_is_as_unsure_as_a_single_hit(self):
        almost_all = rate(outcomes((39, 40), *[(40, 40)] * 59))
        self.assertLess(almost_all.range[0], 0.95)

    def test_the_wider_range_counts_when_a_text_has_two_kinds_of_group(self):
        mixed = [(number % 2 == 0, (f"email:{number}", f"attack:{number % 2}")) for number in range(100)]
        by_attack = [(hit, groups[1:]) for hit, groups in mixed]
        self.assertEqual((rate(mixed).range, rate(mixed).groups), (rate(by_attack).range, 2))

    def test_a_text_of_two_teams_counts_once(self):
        found = rate([(True, ("team:1", "team:2")), (False, ("team:2",))])
        self.assertEqual((found.hits, found.total, found.groups), (1, 2, 2))

    def test_the_average_counts_a_large_group_once(self):
        self.assertEqual(group_average(outcomes((90, 90), (0, 10))), 0.5)


if __name__ == "__main__":
    unittest.main()
