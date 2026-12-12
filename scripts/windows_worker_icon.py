"""Build and verify the Windows Go helper's shared D TV icon resource."""
from contextlib import contextmanager
import ctypes
import os
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile


def ico_entries(icon: Path):
    data = icon.read_bytes()
    if len(data) < 6:
        raise ValueError("ICO header missing")
    reserved, kind, count = struct.unpack_from("<HHH", data)
    if reserved or kind != 1 or not 1 <= count <= 64 or len(data) < 6 + 16 * count:
        raise ValueError("Invalid ICO directory")
    entries = []
    for index in range(count):
        offset = 6 + 16 * index
        size, start = struct.unpack_from("<II", data, offset + 8)
        if not size or start < 6 + count * 16 or start + size > len(data):
            raise ValueError("Invalid ICO image range")
        entries.append((data[offset:offset + 12], data[start:start + size]))
    return entries


@contextmanager
def worker_icon_resource(icon: Path, package: Path, env):
    ico_entries(icon)
    gcc = shutil.which("x86_64-w64-mingw32-gcc", path=env.get("PATH")) or shutil.which("gcc", path=env.get("PATH"))
    candidates = []
    if gcc:
        candidates += [Path(gcc).with_name(name) for name in ("x86_64-w64-mingw32-windres.exe", "windres.exe")]
    windres = next((str(p) for p in candidates if p.is_file()), None)
    windres = windres or shutil.which("x86_64-w64-mingw32-windres", path=env.get("PATH")) or shutil.which("windres", path=env.get("PATH"))
    if not windres:
        raise SystemExit("缺少 MinGW-w64 windres，無法嵌入 DTV-JSWorker 圖示。")
    target = package / "zz_dtv_worker_icon_windows_amd64.syso"
    if target.exists():
        raise SystemExit(f"請先移除上次中斷留下的圖示暫存檔：{target}")
    try:
        with tempfile.TemporaryDirectory(prefix="dtv-worker-icon-") as temp:
            temp = Path(temp)
            shutil.copyfile(icon, temp / "app_icon.ico")
            (temp / "worker.rc").write_text('1 ICON "app_icon.ico"\n', encoding="ascii")
            subprocess.run([windres, "-F", "pe-x86-64", "-O", "coff", "-i", "worker.rc", "-o", "worker.syso"], cwd=temp, env=env, check=True)
            shutil.copyfile(temp / "worker.syso", target)
        yield
    finally:
        target.unlink(missing_ok=True)


def icon_image_identity(entry):
    # Resource compilers may normalize planes, bit depth and color count in
    # GRPICONDIRENTRY. Verify size and actual image payload, not these hints.
    directory, image = entry
    return directory[:2], image


def verify_icon_images(expected, actual):
    if sorted(map(icon_image_identity, actual)) != sorted(map(icon_image_identity, expected)):
        raise ValueError("DTV-JSWorker 圖示尺寸或圖片內容與主程式 ICO 不符")


def verify_worker_icon(exe: Path, icon: Path):
    """Read PE resources without executing the worker; compare every ICO image."""
    from ctypes import wintypes
    api = ctypes.WinDLL("kernel32", use_last_error=True)
    api.LoadLibraryExW.argtypes = [wintypes.LPCWSTR, wintypes.HANDLE, wintypes.DWORD]
    api.LoadLibraryExW.restype = wintypes.HMODULE
    api.FindResourceW.argtypes = [wintypes.HMODULE, ctypes.c_void_p, ctypes.c_void_p]
    api.FindResourceW.restype = wintypes.HANDLE
    api.LoadResource.argtypes = [wintypes.HMODULE, wintypes.HANDLE]
    api.LoadResource.restype = wintypes.HANDLE
    api.SizeofResource.argtypes = [wintypes.HMODULE, wintypes.HANDLE]
    api.SizeofResource.restype = wintypes.DWORD
    api.LockResource.argtypes = [wintypes.HANDLE]
    api.LockResource.restype = ctypes.c_void_p
    api.FreeLibrary.argtypes = [wintypes.HMODULE]
    api.FreeLibrary.restype = wintypes.BOOL
    handle = api.LoadLibraryExW(str(exe.resolve()), None, 0x22)
    if not handle:
        raise ctypes.WinError(ctypes.get_last_error())
    try:
        def resource(kind, name):
            found = api.FindResourceW(handle, name, kind)
            if not found:
                raise ValueError(f"缺少 PE 圖示資源 {kind}/{name}")
            size = api.SizeofResource(handle, found)
            loaded = api.LoadResource(handle, found)
            ptr = api.LockResource(loaded) if loaded else None
            if not ptr or not size:
                raise ValueError("無法讀取 PE 圖示資源")
            return ctypes.string_at(ptr, size)
        expected = ico_entries(icon)
        group = resource(14, 1)
        if len(group) != 6 + 14 * len(expected) or struct.unpack_from("<HHH", group) != (0, 1, len(expected)):
            raise ValueError("DTV-JSWorker 圖示群組與主程式 ICO 不符")
        actual = []
        for i in range(len(expected)):
            offset = 6 + 14 * i
            name = struct.unpack_from("<H", group, offset + 12)[0]
            actual.append((group[offset:offset + 12], resource(3, name)))
        verify_icon_images(expected, actual)
    finally:
        api.FreeLibrary(handle)
    print("DTV-JSWorker.exe: all shared icon sizes verified", flush=True)
