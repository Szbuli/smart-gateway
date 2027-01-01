"""Builds the firmware of a controller. Used by tools/build.py and by the tests of each controller."""

import argparse
import concurrent.futures
import json
import os
import pathlib
import re
import shutil
import struct
import subprocess
import sys
import zipfile
import zlib

COMMON = pathlib.Path(__file__).resolve().parent

# Repeats ota/ota_flash.h
BOOTLOADER = 0x08000000
BOOTLOADER_SIZE = 4 * 1024
SLOTS = {"a": 0x08001000, "b": 0x08008800}
IMAGE_MAX_SIZE = 30 * 1024 - 32
TRAILER_MAGIC = 0x3141544F

CPU = ["-mcpu=cortex-m3", "-mthumb", "-mfloat-abi=soft"]
CFLAGS = CPU + ["--specs=nano.specs", "-std=gnu11", "-ffunction-sections", "-fdata-sections", "-Wall",
                "-DUSE_HAL_DRIVER", "-DSTM32F103xB"]


def run(command):
    result = subprocess.run([str(part) for part in command], capture_output=True, text=True)
    if result.returncode != 0:
        sys.exit(result.stderr or result.stdout)
    return result


def confirmed_trailer(image):
    return struct.pack("<IIIIHH", TRAILER_MAGIC, len(image), zlib.crc32(image), 1, 0, 0) + b"\xff" * 12


def intel_hex(segments):
    lines = []

    def record(address, kind, data):
        body = struct.pack(">BHB", len(data), address, kind) + data
        lines.append(":" + (body + bytes([-sum(body) & 0xFF])).hex().upper())

    for start, data in segments:
        upper = None
        for position in range(0, len(data), 16):
            address = start + position
            if address >> 16 != upper:
                upper = address >> 16
                record(0, 4, struct.pack(">H", upper))
            record(address & 0xFFFF, 0, data[position:position + 16])
    record(0, 1, b"")
    return "\n".join(lines) + "\n"


class Controller:
    """folder has the same name as the release files, and code lists the folders in app with its own source files."""

    def __init__(self, folder, code, device_type):
        self.folder = folder
        self.name = folder.name
        self.app = folder / "app"
        self.build = folder / "build"
        self.code = [self.app / name for name in code]
        self.libraries = [self.app / "Drivers", self.app / "Middlewares"]
        headers = [path for directory in self.code + self.libraries for path in directory.rglob("*.h")]
        self.includes = sorted({path.parent for path in headers}) + [COMMON]
        self.config = next(path for path in headers if path.name == "home_config.h")
        self.device_type = self.read_define(device_type)
        self.tools = None

    def read_define(self, name):
        text = self.config.read_text(encoding="utf-8", errors="replace")
        return int(re.search(rf"#define\s+{name}\s+(\d+)", text).group(1))

    def find_toolchain(self, path=None):
        if path:
            return pathlib.Path(path)
        pinned = json.loads((self.app / ".settings/bundles.store.json").read_text())["bundles"]
        version = next(bundle["version"] for bundle in pinned if bundle["name"] == "gnu-tools-for-stm32")
        bundles = os.environ.get("CUBE_BUNDLE_PATH") or os.path.expandvars("%LOCALAPPDATA%/stm32cube/bundles")
        installed = pathlib.Path(bundles) / "gnu-tools-for-stm32" / version / "bin"
        if installed.is_dir():
            return installed
        compiler = shutil.which("arm-none-eabi-gcc")
        if compiler:
            return pathlib.Path(compiler).parent
        sys.exit(f"gnu-tools-for-stm32 {version} not found. Open the project in VS Code with the STM32 extension, "
                 "or give the directory of arm-none-eabi-gcc with --toolchain.")

    def tool(self, name):
        self.tools = self.tools or self.find_toolchain()
        return self.tools / f"arm-none-eabi-{name}"

    def compile_all(self, sources, directory, flags):
        directory.mkdir(parents=True, exist_ok=True)
        gcc = self.tool("gcc")
        include_flags = [f"-I{include}" for include in self.includes]

        def compile_one(source):
            target = directory / ("_".join(source.relative_to(COMMON.parent).parts) + ".o")
            language = ["-x", "assembler-with-cpp"] if source.suffix == ".s" else []
            result = run([gcc, *CFLAGS, *flags, *include_flags, *language, "-c", source, "-o", target])
            if result.stderr and not any(source.is_relative_to(library) for library in self.libraries):
                print(result.stderr, end="")
            return target

        with concurrent.futures.ThreadPoolExecutor(os.cpu_count()) as pool:
            return list(pool.map(compile_one, sources))

    def link(self, objects, script, name, flags):
        elf = self.build / f"{name}.elf"
        binary = self.build / f"{name}.bin"
        run([self.tool("gcc"), *CPU, *objects, f"-T{script}", "-Wl,--gc-sections", "-static", *flags,
             "--specs=nosys.specs", "--specs=nano.specs", f"-Wl,-Map={self.build / name}.map", "-o", elf])
        run([self.tool("objcopy"), "-O", "binary", elf, binary])
        data = binary.read_bytes()
        return data + b"\xff" * (-len(data) % 4)

    def link_slot(self, objects, slot, name, flags):
        return self.link(objects, COMMON / "slot.ld", name, [f"-Wl,--defsym=__slot_origin__={SLOTS[slot]:#x}", *flags])

    def build_test(self, name, sources, flags=(), slots="a"):
        """Returns an image for each slot. The sources contain the reset handler and the vector table."""
        objects = self.compile_all(sources, self.build / name, ["-Os", *flags])
        return [self.link_slot(objects, slot, f"{name}-{slot}", ["-nostartfiles"]) for slot in slots]

    def build_release(self, optimization):
        sources = sorted(path for directory in self.code + self.libraries for path in directory.rglob("*")
                         if path.suffix in (".c", ".s"))
        sources += [self.app / "startup_stm32f103xb.s", *sorted((COMMON / "ota").glob("*.c"))]
        objects = self.compile_all(sources, self.build / "app", [optimization])
        images = {slot: self.link_slot(objects, slot, f"{self.name}-slot-{slot}",
                                       ["-Wl,--start-group", "-lc", "-lm", "-Wl,--end-group"]) for slot in SLOTS}

        objects = self.compile_all([COMMON / "bootloader/main.c", COMMON / "ota/ota_flash.c"],
                                   self.build / "bootloader", ["-Os"])
        bootloader = self.link(objects, COMMON / "bootloader/bootloader.ld", "bootloader", ["-nostartfiles"])

        version = ".".join(str(self.read_define(f"VERSION_{part}")) for part in ("MAJOR", "MINOR", "PATCH"))
        name = self.build / f"{self.name}-{version}"
        manifest = {"name": self.name, "version": version, "deviceType": self.device_type}
        with zipfile.ZipFile(f"{name}.ota", "w", zipfile.ZIP_DEFLATED) as package:
            package.writestr("manifest.json", json.dumps(manifest, indent=2))
            for slot, image in images.items():
                package.writestr(f"slot_{slot}.bin", image)

        image = images["a"]
        pathlib.Path(f"{name}.hex").write_text(intel_hex([
            (BOOTLOADER, bootloader), (SLOTS["a"], image), (SLOTS["a"] + IMAGE_MAX_SIZE, confirmed_trailer(image))]))

        print(f"bootloader: {len(bootloader)} of {BOOTLOADER_SIZE} bytes")
        largest = max(len(image) for image in images.values())
        print(f"firmware:   {largest} of {IMAGE_MAX_SIZE} bytes, {IMAGE_MAX_SIZE - largest} free")
        print(f"created {name}.hex and {name.name}.ota")

    def main(self, description):
        parser = argparse.ArgumentParser(description=description, formatter_class=argparse.RawDescriptionHelpFormatter)
        parser.add_argument("--toolchain", help="directory of arm-none-eabi-gcc")
        parser.add_argument("--optimization", default="-Os", help="default: -Os")
        arguments = parser.parse_args()
        self.tools = self.find_toolchain(arguments.toolchain)
        self.build_release(arguments.optimization)
