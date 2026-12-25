"""Keeps Windows from slowing the service down.

Windows runs a process without a visible window in a power-saving mode. The model
then needs 22 seconds for a text that normally takes one.
"""

import ctypes
import sys

PROCESS_POWER_THROTTLING = 4
CURRENT_VERSION = 1
EXECUTION_SPEED = 1


class PowerThrottlingState(ctypes.Structure):
    _fields_ = [
        ("version", ctypes.c_ulong),
        ("control_mask", ctypes.c_ulong),
        ("state_mask", ctypes.c_ulong),
    ]


if sys.platform == "win32":
    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel32.GetCurrentProcess.restype = ctypes.c_void_p
    for function in (kernel32.SetProcessInformation, kernel32.GetProcessInformation):
        function.argtypes = [ctypes.c_void_p, ctypes.c_int, ctypes.c_void_p, ctypes.c_ulong]


def run_at_full_speed() -> bool:
    """Returns False when Windows refused, which only costs speed."""
    if sys.platform != "win32":
        return True
    # Taking control of the setting and leaving it off means "never throttle".
    state = PowerThrottlingState(CURRENT_VERSION, EXECUTION_SPEED, 0)
    return bool(
        kernel32.SetProcessInformation(
            kernel32.GetCurrentProcess(),
            PROCESS_POWER_THROTTLING,
            ctypes.byref(state),
            ctypes.sizeof(state),
        )
    )
