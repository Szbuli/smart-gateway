#!/usr/bin/env python3
"""Builds the release files of the sensor controller into firmware/sensor-controller/build.

sensor-controller-<version>.hex  bootloader and firmware, for the first flashing with an ST-LINK
sensor-controller-<version>.ota  update package for firmware/can-ota
"""

import pathlib
import sys

FOLDER = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(FOLDER.parent / "stm32-common"))
from controller import Controller  # noqa: E402

CONTROLLER = Controller(FOLDER, code=["Core"], device_type="DEVICE_TYPE_ID_ALARM_CONTROLLER")

if __name__ == "__main__":
    CONTROLLER.main(__doc__)
