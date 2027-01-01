#!/usr/bin/env python3
"""Runs the tamper tests of firmware/stm32-common with the code of this controller.

Needs the arm-none-eabi toolchain and "pip install unicorn". Run tools/build.py first.
"""

import pathlib
import sys
import unittest

FOLDER = pathlib.Path(__file__).resolve().parent.parent
sys.path[:0] = [str(FOLDER / "tools"), str(FOLDER.parent / "stm32-common/tests")]
from build import CONTROLLER  # noqa: E402
from tamper_tests import TamperTests  # noqa: E402


class TamperTest(TamperTests, unittest.TestCase):
    controller = CONTROLLER
    sources = [CONTROLLER.app / "Core/Src/sensors/input/switch.c", CONTROLLER.app / "Core/Src/stm32f1xx_it.c"]
    topic = 46
    handler, interrupt = "EXTI15_10_IRQHandler", 40


if __name__ == "__main__":
    unittest.main()
