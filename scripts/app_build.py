from dataclasses import dataclass
import os
import re
from urllib.parse import urlsplit


@dataclass(frozen=True)
class BuildVariant:
    all_sources: bool = False

    @property
    def slug(self):
        return 'dtv'

    @property
    def arguments(self):
        return ['--all-sources'] if self.all_sources else []

    @property
    def flutter_arguments(self):
        developer = os.environ.get('DTV_DEVELOPER_PRIVATE_SOURCE_ACCESS', '') == 'true'
        return ['--dart-define=ALL_SOURCES=' + str(self.all_sources).lower(), '--dart-define=STREAMING_ONLY=true',
                '--dart-define=DEVELOPER_PRIVATE_SOURCE_ACCESS=' + str(developer).lower()]

    @property
    def linker_flags(self):
        flags = '-s -w -X duanjuapp/native/core.buildAllSources=' + str(self.all_sources).lower() + ' -X duanjuapp/native/core.buildStreamingOnly=true'
        url = os.environ.get('DTV_HONGGUO_MODULE_UPDATE_URL', '').strip()
        key = os.environ.get('DTV_HONGGUO_MODULE_UPDATE_KEY_HEX', '').strip()
        if url or key:
            parsed = urlsplit(url)
            if (parsed.scheme != 'https' or not parsed.hostname or parsed.username is not None
                    or parsed.password is not None or parsed.query or parsed.fragment
                    or not re.fullmatch(r'[A-Za-z0-9:/._~%+-]+', url)
                    or not re.fullmatch(r'[0-9a-fA-F]{64}', key)):
                raise ValueError('Invalid Hongguo module update configuration')
            flags += ' -X duanjuapp/native/core.hongguoManifestUpdateURL=' + url
            flags += ' -X duanjuapp/native/core.hongguoManifestUpdateKeyHex=' + key
        feed = os.environ.get('DTV_AUTHORIZED_SOURCE_FEED_BASE', '').strip()
        if feed:
            parsed = urlsplit(feed)
            if (parsed.scheme != 'https' or not parsed.hostname or parsed.username is not None
                    or parsed.password is not None or parsed.query or parsed.fragment
                    or parsed.port not in (None, 443)
                    or not re.fullmatch(r'https://[A-Za-z0-9.-]+(?::443)?(?:/[A-Za-z0-9._~-]+)*/?', feed)
                    or any(x in ('.', '..') for x in parsed.path.split('/'))):
                raise ValueError('Invalid authorized source feed configuration')
            flags += ' -X duanjuapp/native/core.authorizedSourceFeedBase=' + feed.rstrip('/')
        if os.environ.get('DTV_DEVELOPER_PRIVATE_SOURCE_ACCESS', '') == 'true':
            flags += ' -X duanjuapp/native/core.developerPrivateSourceAccess=true'
        return flags


def add_variant_argument(parser):
    parser.add_argument('--all-sources', action='store_true',
                        help='建置包含全部片源的 D TV；預設僅包含紅果片源')
