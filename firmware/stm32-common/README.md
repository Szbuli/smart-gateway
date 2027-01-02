# stm32-common

What the firmware of the [sensor](../sensor-controller/README.md) and [relay](../relay-controller/README.md) controllers has in common. [Firmware update over CAN](../../docs/can-ota.md) describes how the update works.

| Path | Contents |
|---|---|
| `bootloader` | Starts the firmware in one of the two slots |
| `ota` | Receives an update. `ota_flash.c` is also part of the bootloader |
| `slot.ld` | Linker script of the firmware |
| `controller.py` | Builds the release files and the test images |
| `tests` | Tests of the update and of the tamper switch |

Each controller provides

- `tools/build.py`, which tells `controller.py` where its own code is,
- `ota_config.h`, with its device type and the topic ID of the update data,
- `otaSendReply()` and `otaRestart()` in `can_support.c`,
- `tests/test_ota.py` and `tests/test_tamper.py`, which run the shared tests with its own code.

## Tests

The tests run the real code in an emulated microcontroller, without a board. `test_ota.py` covers lost frames, faulty firmware and power cuts, and also tests the [uploader](../gateway-updater/internal/canota) that runs on the gateway, so it needs Go. Run the tests of both controllers after a change here. GitHub Actions also runs all tests of both controllers in every pull request that changes them, `stm32-common` or the uploader.

```sh
pip install unicorn
python firmware/sensor-controller/tools/build.py
python firmware/sensor-controller/tests/test_ota.py
python firmware/sensor-controller/tests/test_tamper.py
python firmware/relay-controller/tools/build.py
python firmware/relay-controller/tests/test_ota.py
python firmware/relay-controller/tests/test_tamper.py
```
