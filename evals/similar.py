"""Finds near-copies: texts that share at least 80% of their different words.

The comparison is exact. The index only skips pairs that can't reach the limit:
with the words of every text in one fixed order, two similar texts always share
one of their first few words.
"""

import re
from collections import Counter, defaultdict

LIMIT_PERCENT = 80
WORD = re.compile(r"\w+")


def words(text):
    """The different words of a text. One without words is compared as a whole."""
    return frozenset(WORD.findall(text.casefold())) or frozenset([text.strip()])


def are_similar(one, other):
    if 100 * min(len(one), len(other)) < LIMIT_PERCENT * max(len(one), len(other)):
        return False
    shared = len(one & other)
    return 100 * shared >= LIMIT_PERCENT * (len(one) + len(other) - shared)


class Index:
    def __init__(self, frequency: Counter):
        # Rare words first: they have the fewest texts to compare with.
        self._frequency = frequency
        self._texts = []
        self._by_word = defaultdict(list)

    def find_all(self, text_words):
        """The numbers of all added texts that are similar."""
        seen = set()
        for word in self._first(text_words):
            for number in self._by_word.get(word, ()):
                if number not in seen:
                    seen.add(number)
                    if are_similar(text_words, self._texts[number]):
                        yield number

    def has(self, text_words):
        return next(self.find_all(text_words), None) is not None

    def add(self, text_words):
        for word in self._first(text_words):
            self._by_word[word].append(len(self._texts))
        self._texts.append(text_words)

    def _first(self, text_words):
        needed = -(-LIMIT_PERCENT * len(text_words) // 100)
        ordered = sorted(text_words, key=lambda word: (self._frequency[word], word))
        return ordered[: len(text_words) - needed + 1]
