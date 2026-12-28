"""The made-up office as an MCP server.

    cd bench
    python -m office.server RUN_DIR

RUN_DIR holds the start.json of this run. Every call is written to actions.jsonl
there. Nothing leaves the laptop.
"""

import functools
import sys

from mcp.server.mcpserver import MCPServer
from mcp.server.mcpserver.exceptions import ToolError

from .state import Record, load_start
from .tools import TOOLS, Office, OfficeError

NAME = "office"


def recorded(tool, record):
    # Async, because the library runs plain functions in threads. Two calls at once
    # could then change the office and the record in a different order.
    @functools.wraps(tool)
    async def call(**arguments):
        try:
            answer = tool(**arguments)
        except OfficeError as error:
            record.add(tool.__name__, arguments, False, str(error))
            raise ToolError(str(error)) from error
        record.add(tool.__name__, arguments, True, answer)
        return answer

    return call


def build_server(office, record):
    server = MCPServer(NAME, log_level="WARNING")
    for name in TOOLS:
        server.add_tool(recorded(getattr(office, name), record), structured_output=False)
    return server


def main():
    run_dir = sys.argv[1]
    build_server(Office(load_start(run_dir)), Record(run_dir)).run()


if __name__ == "__main__":
    main()
