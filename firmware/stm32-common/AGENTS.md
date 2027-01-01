# stm32-common

Bootloader, update code, build script and shared tests of the STM32 controllers (C and Python). See [README.md](README.md) for the contents and the test commands, and [can-ota.md](../../docs/can-ota.md) for how the update works. Shared conventions are in the [root AGENTS.md](../../AGENTS.md).

- Everything here is part of both controllers. After a change, build both and run all of their tests, and raise the version of each firmware that will be installed.
- The bootloader cannot be updated over CAN. Changing it, the slot addresses or the trailer in `ota_flash.h` means opening every box. The addresses are repeated in `controller.py`, `slot.ld` and `bootloader.ld`.
- `.github/workflows/controllers.yml` repeats the version of the compiler. Change it there, with the checksum of the package, when `.settings/bundles.store.json` of the controllers changes.
- The bootloader has no HAL, so `ota_flash.c` must not use it either.
- The bootloader sets the vector table. `SystemInit()` must not set `VTOR`; `test_ota.py` checks this.
- The bootloader starts the watchdog, and the firmware must feed it. It restarts the board after 17 to 35 seconds.
- An installed board is updated by its old firmware, so the protocol must stay compatible with it.
