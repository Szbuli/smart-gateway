# can-ota

Updates the firmware of a CAN device from the gateway, without opening its box. `can_ota.py` is one file and needs only Python 3.7 or newer, which Raspberry Pi OS contains. It is not part of a Docker image: run it by hand on the gateway that the device is connected to.

| Device | Status |
|---|---|
| [sensor-controller](../sensor-controller/OTA.md) | supported from firmware 1.1.0 |
| [relay-controller](../relay-controller/OTA.md) | supported from firmware 1.1.0 |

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

`mqtt-gateway` can keep running. It does not know the topic IDs of the update, so it logs harmless errors about the replies of the device.

Anyone with access to the CAN bus can install a firmware, because the packages are not signed.

## Protocol

The [frames](../../docs/can-protocol.md#frames) are the usual ones. The topic IDs are not in `config.csv`, because `mqtt-gateway` does not handle them. Devices of different types can have the same device ID, so each type has its own three topic IDs:

| Sensor controller | Relay controller | Direction | Contents |
|---|---|---|---|
| 300 | 310 | to the device | byte 0: command, then its parameters |
| 301 | 311 | to the device | byte 0: frame number within the block, bytes 1-7: data |
| 302 | 312 | from the device | byte 0: command, byte 1: status (0 is success), then the result |

| Command | Parameters | Result |
|---|---|---|
| 1 info | | device type, slot, on trial, version (3 bytes) |
| 2 begin | device type, size (2 bytes), CRC-32 (4 bytes) | |
| 3 resync | | offset of the next block (2 bytes) |
| 4 end | | |
| 5 restart | | |
| 6 confirm | | |

Numbers are little-endian. The image is sent in blocks of 256 bytes. After each block the device sends a reply with command 16 and the offset of the next block. If it does not arrive, the updater asks for the offset with *resync* and continues from there.

## Package

A `.ota` file is a zip archive with `manifest.json` (`name`, `version` and the numeric `deviceType`) and the firmware linked for each of the two slots, `slot_a.bin` and `slot_b.bin`. The updater sends the one for the slot that is not running.

To support another type of device, add it to `FIRST_TOPIC_ID` and `DEVICE_TYPES` in `can_ota.py`.

## Tests

`test_ota.py` of the [sensor controller](../sensor-controller/OTA.md#tests) and of the [relay controller](../relay-controller/OTA.md#tests) tests this script with the real bootloader and firmware code in an emulated microcontroller. Run both after a change here.
