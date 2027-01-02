# Firmware update over CAN

The [sensor](../firmware/sensor-controller/README.md) and [relay](../firmware/relay-controller/README.md) controllers can be updated from the gateway, without opening their boxes. A board keeps working during the download, and returns to the previous firmware if the new one does not work.

**All relays of a relay controller switch off when it restarts at the end of the update. They stay off until the next command, except the ones with [power outage memory](../firmware/relay-controller/README.md#state-of-the-relays).** If the new firmware fails, the board restarts once more.

## Install an update

The board needs firmware 1.1.0 or newer that was flashed once with an ST-LINK from the `.hex` file, see *Build and flash* of the [sensor controller](../firmware/sensor-controller/README.md#build-and-flash) or the [relay controller](../firmware/relay-controller/README.md#build-and-flash).

1. Raise the version in `home_config.h` in the pull request that changes the firmware. After the merge, GitHub Actions creates a release with the package.
2. Set the version under `x-can-firmware` in `firmware/docker-compose.yaml`, in the same pull request or in a later one.

In the night after the merge, [gateway-updater](../firmware/gateway-updater/README.md#can-devices) installs it on every device of that type. It can also install a package by hand, for example to try one that is not released yet.

Anyone with access to the CAN bus can install a firmware, because the packages are not signed.

## How it works

| Address | Size | Contents |
|---|---|---|
| `0x08000000` | 4 KB | bootloader, never changed by an update |
| `0x08001000` | 30 KB | slot A |
| `0x08008800` | 30 KB | slot B |

The running firmware writes the new one to the other slot. The firmware is not relocatable, so a package contains it twice, linked for each slot. The last 32 bytes of a slot are its trailer, with the size, CRC, sequence number and two flags: *tried* and *confirmed*.

At every start the bootloader checks the CRC of both slots and starts the newest one that is confirmed or was not tried yet. It sets *tried* before it starts a firmware that is not confirmed, so such a firmware gets one chance. The board returns to the previous version if, before the confirmation,

- the firmware hangs or crashes, and the watchdog restarts the board after about 26 seconds,
- no confirmation arrives in 90 seconds, for example because CAN does not work,
- the board loses power, or restarts because someone changed one of its settings. Do not change settings during an update.

After the confirmation there is no automatic return. The settings and counters in the FRAM or EEPROM are not part of the update, so a new version must keep their layout, or the previous one could not read them.

The bootloader, the code that receives the update and the build script are in [stm32-common](../firmware/stm32-common/README.md).

## Protocol

The [frames](can-protocol.md#frames) are the usual ones. `mqtt-gateway` ignores their topic IDs, which have the `ignore` converter in `config.csv`. Devices of different types can have the same device ID, so each type has its own three topic IDs:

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

To support another type of device, add it to `deviceTypes` in [device.go](../firmware/gateway-updater/internal/canota/device.go).
