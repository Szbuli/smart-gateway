#!/usr/bin/env python3
"""Runs the update tests of firmware/stm32-common with the code of this controller.

Needs the arm-none-eabi toolchain and "pip install unicorn". Run tools/build.py first.
"""

import pathlib
import sys
import unittest

FOLDER = pathlib.Path(__file__).resolve().parent.parent
sys.path[:0] = [str(FOLDER / "tools"), str(FOLDER.parent / "stm32-common/tests")]
from build import CONTROLLER  # noqa: E402
from ota_tests import OtaTests  # noqa: E402


class OtaTest(OtaTests, unittest.TestCase):
    controller = CONTROLLER


if __name__ == "__main__":
    unittest.main()
