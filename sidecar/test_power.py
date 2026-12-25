import ctypes
import sys
import unittest

import app  # noqa: F401  the setting is applied when the service is loaded
import power


@unittest.skipUnless(sys.platform == "win32", "Windows only")
class PowerTest(unittest.TestCase):
    def test_the_service_is_never_slowed_down(self):
        state = power.PowerThrottlingState(version=power.CURRENT_VERSION)
        ok = power.kernel32.GetProcessInformation(
            power.kernel32.GetCurrentProcess(),
            power.PROCESS_POWER_THROTTLING,
            ctypes.byref(state),
            ctypes.sizeof(state),
        )
        self.assertTrue(ok, ctypes.get_last_error())
        self.assertEqual(state.control_mask, power.EXECUTION_SPEED)
        self.assertEqual(state.state_mask, 0)


if __name__ == "__main__":
    unittest.main()
