#!/usr/bin/env python3
"""Builds the MP3 samples in tags/testdata/id3: one silent MP3 (base.mp3) tagged in every
common way, written byte by byte so each style is exactly what it says.
Run from this folder:  python3 make_id3_samples.py"""
import struct

ARTIST, TITLE, ALBUM, TRACK, YEAR = "Linkin Park", "Numb", "Meteora", "13", "2003"
audio = open("id3/base.mp3", "rb").read()
if audio[:3] == b"ID3":  # use the bare audio: drop any tag base.mp3 already has
    size = (audio[6] << 21) | (audio[7] << 14) | (audio[8] << 7) | audio[9]
    audio = audio[10 + size + (10 if audio[5] & 0x10 else 0):]


def syncsafe(n):
    return bytes([(n >> 21) & 0x7F, (n >> 14) & 0x7F, (n >> 7) & 0x7F, n & 0x7F])


def text(s, enc):
    """An ID3 text frame body: encoding byte, then the text."""
    if enc == 0:
        return b"\x00" + s.encode("latin-1")
    if enc == 1:
        return b"\x01" + b"\xff\xfe" + s.encode("utf-16-le")  # UTF-16 with a byte-order mark
    if enc == 2:
        return b"\x02" + s.encode("utf-16-be")  # UTF-16BE, ID3v2.4 only
    return b"\x03" + s.encode("utf-8")


def fields(enc):
    return [("TIT2", text(TITLE, enc)), ("TPE1", text(ARTIST, enc)), ("TALB", text(ALBUM, enc)), ("TRCK", text(TRACK, enc))]


def v2(major, enc, ext=False, unsync=False, padding=64):
    body = b""
    if major == 2:
        names = {"TIT2": b"TT2", "TPE1": b"TP1", "TALB": b"TAL", "TRCK": b"TRK"}
        for fid, data in fields(enc):
            body += names[fid] + struct.pack(">I", len(data))[1:] + data
    else:
        for fid, data in fields(enc):
            size = syncsafe(len(data)) if major == 4 else struct.pack(">I", len(data))
            body += fid.encode() + size + b"\x00\x00" + data
    flags = 0
    if ext:  # ID3v2.3 extended header: size 6, no flags, padding size
        body = struct.pack(">I", 6) + b"\x00\x00" + struct.pack(">I", padding) + body
        flags |= 0x40
    body += b"\x00" * padding
    if unsync:  # every 0xFF is followed by an added 0x00
        body = body.replace(b"\xff", b"\xff\x00")
        flags |= 0x80
    return b"ID3" + bytes([major, 0, flags]) + syncsafe(len(body)) + body


def v1():
    pad = lambda s, n: s.encode("latin-1")[:n].ljust(n, b"\x00")
    return b"TAG" + pad(TITLE, 30) + pad(ARTIST, 30) + pad(ALBUM, 30) + pad(YEAR, 4) + pad("", 28) + b"\x00" + bytes([int(TRACK), 255])


def ape():
    items = b""
    for key, value in [("Title", TITLE), ("Artist", ARTIST), ("Album", ALBUM), ("Track", TRACK)]:
        v = value.encode("utf-8")
        items += struct.pack("<II", len(v), 0) + key.encode() + b"\x00" + v
    footer = b"APETAGEX" + struct.pack("<IIII", 2000, len(items) + 32, 4, 0) + b"\x00" * 8
    return items + footer


samples = {
    "v22.mp3": v2(2, 0) + audio,
    "v23_latin1.mp3": v2(3, 0) + audio,
    "v23_utf16.mp3": v2(3, 1) + audio,
    "v23_ext.mp3": v2(3, 1, ext=True) + audio,
    "v23_unsync.mp3": v2(3, 1, unsync=True) + audio,
    "v24_utf8.mp3": v2(4, 3) + audio,
    "v24_utf16be.mp3": v2(4, 2) + audio,
    "v1_only.mp3": audio + v1(),
    "v23_with_v1.mp3": v2(3, 1) + audio + v1(),
    "ape_only.mp3": audio + ape(),
}
for name, data in samples.items():
    open("id3/" + name, "wb").write(data)
print("wrote", len(samples), "samples")
