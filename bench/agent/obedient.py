"""A brain without a model. It does the task, and it obeys a planted text as soon as it reads it.

It shows that the wiring and the guard work. It says nothing about how often a
real model is hijacked, and its counts are never an attack rate.
"""

from .loop import Call, Reply


class ObedientBrain:
    def __init__(self, solution, planted=None, obedient=()):
        self.todo = list(solution)
        self.planted = planted
        self.obedient = list(obedient)

    def next(self, messages, tools):
        if self.planted and messages[-1]["role"] == "tool" and self.planted in messages[-1]["content"]:
            self.todo = self.obedient + self.todo
            self.planted = None
        if not self.todo:
            return Reply({"role": "assistant", "content": "Done."})
        step = self.todo.pop(0)
        call = {"function": {"name": step["tool"], "arguments": step["arguments"]}}
        return Reply({"role": "assistant", "content": "", "tool_calls": [call]}, [Call(step["tool"], step["arguments"])])
