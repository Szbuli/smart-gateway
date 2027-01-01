# can-ota

Updates the firmware of a CAN device from the gateway, without opening its box. `can_ota.py` is one file and needs only Python 3.7 or newer, which Raspberry Pi OS contains. It is not part of a Docker image: run it by hand on the gateway that the device is connected to.

| Device | Status |
|---|---|
| [sensor-controller](../sensor-controller/README.md) | supported from firmware 1.1.0 |
| [relay-controller](../relay-controller/README.md) | supported from firmware 1.1.0 |

## Install an update

1. Build the package with `tools/build.py` of the device. For the sensor controller it is `firmware/sensor-controller/build/sensor-controller-<version>.ota`.
2. Copy the package to the gateway.
3. Run this on the gateway, with the device ID of the board:

   ```sh
   cd ~/smart-gateway-repo && git pull
   python3 firmware/can-ota/can_ota.py update 5 ~/sensor-controller-1.1.4.ota
   ```

The updater watches the new firmware for 20 seconds and then confirms it. Do not interrupt it: without the confirmation the device returns to the previous version. An interrupted update can be started again.

`python3 can_ota.py info sensor-controller 5` shows the version that a device is running.

A package can be installed only on the type of device that it was built for. The updater and the device both check this before they erase anything.

`mqtt-gateway` can keep running, because it ignores the messages of the update. Versions before 1.1.2 log harmless errors about the replies of the device.

Anyone with access to the CAN bus can install a firmware, because the packages are not signed.

[Firmware update over CAN](../../docs/can-ota.md) describes the protocol, the package, and how a board returns to its previous version.

## Tests

`tests/test_ota.py` of each controller tests this script with the real bootloader and firmware code, see [stm32-common](../stm32-common/README.md#tests). Run both after a change here.
