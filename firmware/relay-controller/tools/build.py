#!/usr/bin/env python3
"""Builds the release files of the relay controller into firmware/relay-controller/build.

relay-controller-<version>.hex  bootloader and firmware, for the first flashing with an ST-LINK
relay-controller-<version>.ota  update package for firmware/can-ota
"""

import pathlib
import sys

FOLDER = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(FOLDER.parent / "stm32-common"))
from controller import Controller  # noqa: E402

CONTROLLER = Controller(FOLDER, code=["Inc", "Src"], device_type="DEVICE_TYPE_ID_RELAY_CONTROLLER")

if __name__ == "__main__":
    CONTROLLER.main(__doc__)
