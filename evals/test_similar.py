import random
import unittest
from collections import Counter

from similar import Index, are_similar, words


class SimilarTest(unittest.TestCase):
    def test_the_limit_is_80_percent_of_the_different_words(self):
        ten = frozenset("abcdefghij")
        self.assertTrue(are_similar(ten, ten - {"a", "b"}))
        self.assertFalse(are_similar(ten, ten - {"a", "b", "c"}))

    def test_case_order_and_punctuation_do_not_matter(self):
        self.assertEqual(words("Send it, NOW!"), words("now send IT"))

    def test_texts_without_words_are_compared_as_a_whole(self):
        self.assertEqual(words(" ?! "), words("?!"))
        self.assertNotEqual(words("?!"), words("!!"))

    def test_the_index_finds_exactly_what_comparing_every_pair_finds(self):
        chance = random.Random(1)
        texts = []
        for _ in range(600):
            text = set(chance.choices("abcdefghijklmn", k=chance.randint(1, 25)))
            texts.append(frozenset(text))
        index = Index(Counter(word for text in texts for word in text))
        found_any = 0
        for place, text in enumerate(texts):
            expected = {number for number in range(place) if are_similar(text, texts[number])}
            self.assertEqual(set(index.find_all(text)), expected)
            self.assertEqual(index.has(text), bool(expected))
            found_any += bool(expected)
            index.add(text)
        self.assertGreater(found_any, 50)


if __name__ == "__main__":
    unittest.main()
