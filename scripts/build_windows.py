import argparse
import hashlib
import os
import shutil
import subprocess
import sys
from pathlib import Path

from app_build import BuildVariant, add_variant_argument
from windows_worker_icon import worker_icon_resource, verify_worker_icon

root = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
add_variant_argument(parser)
options = parser.parse_args()
variant = BuildVariant(options.all_sources)

env = os.environ.copy()
env.setdefault('GOPROXY', 'https://goproxy.cn,direct')
env.setdefault('GOSUMDB', 'off')

# 正規化編譯期注入的授權源端點變數，供原生建置腳本透過 -ldflags 讀取
feed_base = env.get('DTV_AUTHORIZED_SOURCE_FEED_BASE', '').strip()
if feed_base:
    env['DTV_AUTHORIZED_SOURCE_FEED_BASE'] = feed_base
else:
    env.pop('DTV_AUTHORIZED_SOURCE_FEED_BASE', None)

flutter = shutil.which('flutter')
if not flutter:
    raise SystemExit('請先將 Flutter SDK 的 bin 目錄加入 PATH。')

# Ensure the executable embeds the same D TV vector artwork used by Android.
subprocess.run(
    [sys.executable, str(root / 'scripts' / 'generate_brand_assets.py')],
    cwd=root, env=env, check=True,
)
subprocess.run(
    [sys.executable, str(root / 'scripts' / 'build_native.py'), '--platform', 'windows', *variant.arguments],
    cwd=root, env=env, check=True,
)
subprocess.run([flutter, 'pub', 'get'], cwd=root, env=env, check=True)

# Stage the same pinned ANGLE archive outside Flutter's transient CMake
# directory. Both sources are official GitHub release endpoints.
archive_dir = root / 'dist' / 'windows-native-archives'
archive_dir.mkdir(parents=True, exist_ok=True)
angle = archive_dir / 'ANGLE-v1.0.1.7z'
angle_digest = 'cc5911bb15d596fd5a2b362613ad35b7093b427117269a7359054a65746a5f9a'


def valid_angle(path):
    return (
        path.is_file()
        and path.stat().st_size == 5035414
        and hashlib.sha256(path.read_bytes()).hexdigest() == angle_digest
    )


if not valid_angle(angle):
    angle.unlink(missing_ok=True)
    curl = shutil.which('curl.exe')
    if curl:
        for address, accept in [
            ('https://github.com/alexmercerind/flutter-windows-ANGLE-OpenGL-ES/releases/download/v1.0.1/ANGLE.7z', 'application/octet-stream'),
            ('https://api.github.com/repos/alexmercerind/flutter-windows-ANGLE-OpenGL-ES/releases/assets/195530655', 'application/octet-stream'),
        ]:
            temporary = angle.with_suffix('.download')
            temporary.unlink(missing_ok=True)
            result = subprocess.run([
                curl, '--fail', '--location', '--silent', '--show-error',
                '--retry', '3', '--retry-all-errors', '--retry-delay', '3',
                '--connect-timeout', '15', '--max-time', '90',
                '--proto', '=https', '--proto-redir', '=https',
                '-H', 'Accept: ' + accept, '-o', str(temporary), address,
            ], cwd=root, env=env)
            if result.returncode == 0 and valid_angle(temporary):
                temporary.replace(angle)
                break
            temporary.unlink(missing_ok=True)
    if not valid_angle(angle):
        print('ANGLE prefetch unavailable; using CMake verified download fallback.')

env['DTV_WINDOWS_NATIVE_ARCHIVES'] = str(archive_dir)
subprocess.run([flutter, 'build', 'windows', '--release', '--no-pub', *variant.flutter_arguments], cwd=root, env=env, check=True)

# Reuse the exact multi-size ICO generated for the main D TV executable.
updater_icon = root / 'windows' / 'runner' / 'resources' / 'app_icon.ico'
if not updater_icon.is_file() or updater_icon.stat().st_size < 1024:
    raise SystemExit('DTV-Updater.exe 缺少主程式共用圖示 app_icon.ico。')

# Publish a self-contained helper so the app can update its own Windows bundle.
dotnet = shutil.which('dotnet')
if not dotnet:
    raise SystemExit('建置 Windows 獨立更新器需要 .NET 10 SDK，請先安裝並加入 PATH。')
updater_output = root / 'dist' / 'windows-updater'
if updater_output.exists():
    shutil.rmtree(updater_output)
subprocess.run(
    [
        dotnet, 'publish', str(root / 'windows_updater' / 'DTVUpdater.csproj'),
        '--configuration', 'Release',
        '--runtime', 'win-x64',
        '--self-contained', 'true',
        '-p:PublishSingleFile=true',
        '-p:IncludeNativeLibrariesForSelfExtract=true',
        '--output', str(updater_output),
    ],
    cwd=root, env=env, check=True,
)
updater = updater_output / 'DTV-Updater.exe'
if not updater.is_file() or updater.stat().st_size < 1024:
    raise SystemExit('DTV-Updater.exe 未成功產生或檔案不完整。')

bundle = root / 'build' / 'windows' / 'x64' / 'runner' / 'Release'
shutil.copy2(updater, bundle / 'DTV-Updater.exe')
subprocess.run([str(bundle / 'DTV-Updater.exe'), '--self-test'], cwd=root, env=env, check=True)

worker_env = env.copy()
worker_env.update({'GOOS': 'windows', 'GOARCH': 'amd64', 'CGO_ENABLED': '0'})
worker = bundle / 'DTV-JSWorker.exe'
with worker_icon_resource(updater_icon, root / 'native' / 'cmd' / 'hongguo-js-worker', worker_env):
    subprocess.run(
        ['go', 'build', '-trimpath', '-o', str(worker), './cmd/hongguo-js-worker'],
        cwd=root / 'native', env=worker_env, check=True,
    )
subprocess.run([sys.executable, str(root / 'scripts' / 'test_windows_worker_icon.py')], cwd=root, env=env, check=True)
verify_worker_icon(worker, updater_icon)
subprocess.run([sys.executable, str(root / 'scripts' / 'test_hongguo_worker.py'), str(worker)], cwd=root, env=env, check=True)

subprocess.run(
    [sys.executable, str(root / 'scripts' / 'package_release.py'), '--platform', 'windows', *variant.arguments],
    cwd=root, env=env, check=True,
)
