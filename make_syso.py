"""Builds a Windows resource object (.syso) with the app icon and manifest for the Go linker."""
import struct, io, sys
from PIL import Image, ImageDraw

import os
from PIL import ImageFilter
SRC = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'assets', 'icon.png')
_master = Image.open(SRC).convert('RGBA')

def draw(size):
    """Scales the icon (assets/icon.png) down to this size; small sizes get a little
    sharpening so the hat, reel and notes stay distinct."""
    im = _master.resize((size, size), Image.LANCZOS)
    if size <= 48:
        im = im.filter(ImageFilter.UnsharpMask(radius=0.6, percent=60, threshold=1))
    return im

sizes = [16, 20, 24, 32, 40, 48, 64, 128, 256]
images = []
for s in sizes:
    b = io.BytesIO()
    draw(s).save(b, 'PNG')
    images.append((s, b.getvalue()))
# also an .ico for reference
import tempfile
_tmp = tempfile.mkdtemp(prefix='se-icon-')
ICO = os.path.join(_tmp, 'icon.ico')
draw(256).save(ICO, sizes=[(s, s) for s in sizes])

manifest = b'''<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="MediaRenamer" version="1.0.0.0"/>
  <description>Media Renamer</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges>
    <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
  </requestedPrivileges></security></trustInfo>
  <dependency><dependentAssembly>
    <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
  </dependentAssembly></dependency>
  <application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
    <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
    <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
  </windowsSettings></application>
</assembly>
'''

grp = struct.pack('<HHH', 0, 1, len(images))
for i, (s, data) in enumerate(images):
    grp += struct.pack('<BBBBHHIH', s % 256, s % 256, 0, 0, 1, 32, len(data), i + 1)

# ---- VERSIONINFO (RT_VERSION) so the .exe Properties > Details show name and version ----
import re as _re
# the version comes from main.go ("1.0", "1.1 RC1"): the product version shows it as
# written; the file version is four numbers, an RC number last ("1.1 RC1" -> 1.1.0.1)
_vtext = _re.search(r'const version = "([^"]+)"', open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'main.go')).read()).group(1)
_m = _re.match(r'(\d+)\.(\d+)(?:\.(\d+))?(?:\s*RC\s*(\d+))?', _vtext, _re.I)
VER = tuple(int(x or 0) for x in _m.groups())
VER_TEXT = _vtext
def wstr(s): return s.encode('utf-16-le') + b'\x00\x00'

def node(key, value, wType, children):
    """Build a version-info node with the alignment Windows requires."""
    buf = bytearray(6)          # room for wLength, wValueLength, wType
    buf += wstr(key)
    while len(buf) % 4: buf += b'\x00'
    if value:
        buf += value
        while len(buf) % 4: buf += b'\x00'
    for c in children:
        buf += c
        while len(buf) % 4: buf += b'\x00'
    wValueLength = (len(value) // 2 if wType == 1 else len(value)) if value else 0
    struct.pack_into('<HHH', buf, 0, len(buf), wValueLength, wType)
    return bytes(buf)

def strnode(key, val):
    return node(key, wstr(val), 1, [])

strs = [
    strnode('CompanyName', 'Scrape Expectations'),
    strnode('FileDescription', 'Scrape Expectations - media file renamer'),
    strnode('FileVersion', '%d.%d.%d.%d' % VER),
    strnode('InternalName', 'ScrapeExpectations'),
    strnode('LegalCopyright', ''),
    strnode('OriginalFilename', 'ScrapeExpectations.exe'),
    strnode('ProductName', 'Scrape Expectations'),
    strnode('ProductVersion', VER_TEXT),
]
string_table = node('040904B0', b'', 1, strs)                 # lang 0409, codepage 04B0 (Unicode)
string_file_info = node('StringFileInfo', b'', 1, [string_table])
var = node('Translation', struct.pack('<HH', 0x0409, 0x04B0), 0, [])
var_file_info = node('VarFileInfo', b'', 1, [var])

# VS_FIXEDFILEINFO: 13 DWORDs (52 bytes)
ffi = struct.pack('<IIIIIIIIIIIII',
    0xFEEF04BD, 0x00010000,
    (VER[0] << 16) | VER[1], (VER[2] << 16) | VER[3],
    (VER[0] << 16) | VER[1], (VER[2] << 16) | VER[3],
    0x3F, 0, 0x40004, 1, 0, 0, 0)
version_res = node('VS_VERSION_INFO', ffi, 0, [string_file_info, var_file_info])

# resources: type -> [(id, lang, data)]
res = {3: [(i + 1, 0x409, d) for i, (_, d) in enumerate(images)], 14: [(1, 0x409, grp)],
       16: [(1, 0x409, version_res)], 24: [(1, 0x409, manifest)]}

# lay out: root dir, type dirs, id dirs (lang level), data entries, then data
def dirsize(n): return 16 + 8 * n
types = sorted(res)
off = dirsize(len(types))
type_off = {}
for t in types:
    type_off[t] = off; off += dirsize(len(res[t]))
name_off = {}
for t in types:
    for (i, l, d) in res[t]:
        name_off[(t, i)] = off; off += dirsize(1)
entry_off = {}
for t in types:
    for (i, l, d) in res[t]:
        entry_off[(t, i)] = off; off += 16
data_off = {}
for t in types:
    for (i, l, d) in res[t]:
        off = (off + 7) & ~7
        data_off[(t, i)] = off; off += len(d)
total = (off + 7) & ~7

buf = bytearray(total)
def dirhdr(at, n): struct.pack_into('<IIHHHH', buf, at, 0, 0, 0, 0, 0, n)
dirhdr(0, len(types))
for k, t in enumerate(types):
    struct.pack_into('<II', buf, 16 + 8 * k, t, 0x80000000 | type_off[t])
    dirhdr(type_off[t], len(res[t]))
    for j, (i, l, d) in enumerate(res[t]):
        struct.pack_into('<II', buf, type_off[t] + 16 + 8 * j, i, 0x80000000 | name_off[(t, i)])
        dirhdr(name_off[(t, i)], 1)
        struct.pack_into('<II', buf, name_off[(t, i)] + 16, l, entry_off[(t, i)])
        struct.pack_into('<IIII', buf, entry_off[(t, i)], data_off[(t, i)], len(d), 0, 0)
        buf[data_off[(t, i)]:data_off[(t, i)] + len(d)] = d

relocs = [entry_off[(t, i)] for t in types for (i, l, d) in res[t]]
hdr_size = 20 + 40
raw_ptr = hdr_size
rel_ptr = raw_ptr + total
sym_ptr = rel_ptr + 10 * len(relocs)
out = bytearray()
out += struct.pack('<HHIIIHH', 0x8664, 1, 0, sym_ptr, 1, 0, 0)
out += struct.pack('<8sIIIIIIHHI', b'.rsrc', 0, 0, total, raw_ptr, rel_ptr, 0, len(relocs), 0, 0x40000040)
out += buf
for r in relocs:
    out += struct.pack('<IIH', r, 0, 3)  # IMAGE_REL_AMD64_ADDR32NB against symbol 0
out += struct.pack('<8sIhHBB', b'.rsrc', 0, 1, 0, 3, 0)
out += struct.pack('<I', 4)
open(sys.argv[1], 'wb').write(out)
print('wrote', sys.argv[1], len(out), 'bytes')
