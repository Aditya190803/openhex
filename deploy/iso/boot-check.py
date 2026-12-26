#!/usr/bin/env python3
"""Boot an installer ISO in QEMU without a screen and watch its serial console.

    python3 -I boot-check.py --iso openhex-25.10.1.iso --firmware uefi --media usb

Passes when TrueNAS's installer menu ("Install/Upgrade") shows on the serial
console. With --shell (the default) it then picks the menu's "Shell" entry and
checks, inside the running installer, that the OpenHex files are in /data and
that the patched installer modules import. Used by test-iso.sh.
"""

import argparse
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time

ANSI = re.compile(rb"\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b[()][0-9A-Za-z]|\x1b[=>78]|[\x0e\x0f]")

# GRUB's menu entry, e.g. "Start TrueNAS SCALE Installation".
GRUB_ENTRY = re.compile(rb"Start [A-Za-z ]{0,40}Installation")

OVMF_PAIRS = [
    ("/usr/share/OVMF/OVMF_CODE_4M.fd", "/usr/share/OVMF/OVMF_VARS_4M.fd"),
    ("/usr/share/OVMF/OVMF_CODE.fd", "/usr/share/OVMF/OVMF_VARS.fd"),
    ("/usr/share/edk2/ovmf/OVMF_CODE.fd", "/usr/share/edk2/ovmf/OVMF_VARS.fd"),
    ("/usr/share/edk2/x64/OVMF_CODE.4m.fd", "/usr/share/edk2/x64/OVMF_VARS.4m.fd"),
]
OVMF_SINGLE = ["/usr/share/ovmf/OVMF.fd", "/usr/share/qemu/OVMF.fd"]

# Typed at the installer's shell. The marker is assembled at run time so the
# echoed command line itself cannot match it.
SHELL_CHECK = (
    "ls -l /data/openhex/ && "
    "python3 -c 'import truenas_installer.install, truenas_installer.installer_menu, truenas_installer.openhex as o; "
    "print(\"OPENHEX\" + \"-CHECK-\" + \"OK\")'\r"
)


def qemu_command(args, tmp, sock):
    cmd = [
        args.qemu,
        "-machine", "q35",
        "-m", str(args.memory),
        "-smp", "2",
        "-display", "none",
        # Without a graphics card, the BIOS boot of even the official TrueNAS ISO
        # resets at the GRUB menu on GitHub's runners. Real PCs have one.
        "-vga", "std",
        "-monitor", "none",
        "-no-reboot",
        "-chardev", f"socket,id=s0,path={sock},server=on,wait=on",
        "-serial", "chardev:s0",
        "-nic", "user,model=virtio-net-pci",
    ]
    if os.access("/dev/kvm", os.R_OK | os.W_OK):
        cmd += ["-enable-kvm", "-cpu", "host"]
    else:
        print("boot-check: /dev/kvm not usable, running without KVM (slow)", flush=True)
        cmd += ["-cpu", "max"]

    if args.firmware == "uefi":
        for code, vars_ in OVMF_PAIRS:
            if os.path.exists(code) and os.path.exists(vars_):
                vars_copy = os.path.join(tmp, "OVMF_VARS.fd")
                shutil.copyfile(vars_, vars_copy)
                cmd += [
                    "-drive", f"if=pflash,format=raw,unit=0,readonly=on,file={code}",
                    "-drive", f"if=pflash,format=raw,unit=1,file={vars_copy}",
                ]
                break
        else:
            single = next((p for p in OVMF_SINGLE if os.path.exists(p)), None)
            if single is None:
                sys.exit("boot-check: no OVMF firmware found (apt-get install ovmf)")
            cmd += ["-bios", single]

    if args.media == "usb":
        # How people will use it: the image written to a USB stick.
        cmd += [
            "-device", "qemu-xhci,id=xhci",
            "-drive", f"if=none,id=stick,format=raw,readonly=on,file={args.iso}",
            "-device", "usb-storage,bus=xhci.0,drive=stick,removable=on,bootindex=0",
        ]
    else:
        cmd += [
            "-drive", f"if=none,id=cd,media=cdrom,readonly=on,file={args.iso}",
            "-device", "ide-cd,drive=cd,bootindex=0",
        ]

    # An empty disk to install to, so the machine looks like a real one.
    disk = os.path.join(tmp, "disk.img")
    with open(disk, "wb") as f:
        f.truncate(20 << 30)
    cmd += [
        "-drive", f"if=none,id=disk0,format=raw,file={disk}",
        "-device", "virtio-blk-pci,drive=disk0,bootindex=1",
    ]
    return cmd


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--iso", required=True)
    ap.add_argument("--firmware", choices=["bios", "uefi"], default="uefi")
    ap.add_argument("--media", choices=["usb", "cdrom"], default="usb")
    ap.add_argument("--timeout", type=int, default=1200, help="seconds (default 1200)")
    ap.add_argument("--memory", type=int, default=4096, help="MiB (default 4096)")
    ap.add_argument("--log", help="write the raw serial console here")
    ap.add_argument("--no-shell", dest="shell", action="store_false",
                    help="stop at the installer menu; do not check the OpenHex files from its shell")
    ap.add_argument("--qemu", default="qemu-system-x86_64")
    args = ap.parse_args()
    args.iso = os.path.abspath(args.iso)
    if not os.path.isfile(args.iso):
        sys.exit(f"boot-check: no such file: {args.iso}")

    tmp = tempfile.mkdtemp(prefix="openhex-boot-")
    sock = os.path.join(tmp, "serial.sock")
    cmd = qemu_command(args, tmp, sock)
    print("boot-check: " + " ".join(cmd), flush=True)
    log = open(args.log, "wb") if args.log else None
    proc = subprocess.Popen(cmd, stdin=subprocess.DEVNULL)
    conn = None
    seen = b""
    ok = False
    try:
        deadline = time.monotonic() + 30
        while conn is None:
            if proc.poll() is not None:
                sys.exit(f"boot-check: qemu exited with code {proc.returncode}")
            try:
                conn = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                conn.connect(sock)
            except OSError:
                conn = None
                if time.monotonic() > deadline:
                    sys.exit("boot-check: could not connect to qemu's serial console")
                time.sleep(0.2)
        conn.settimeout(1)

        start = time.monotonic()
        deadline = start + args.timeout
        stage = "grub"
        stage_at = start
        sent_grub_key = False

        def say(msg):
            print(f"boot-check: [{int(time.monotonic() - start):4d}s] {msg}", flush=True)

        while time.monotonic() < deadline:
            try:
                data = conn.recv(65536)
                if not data:
                    say("serial console closed")
                    break
            except TimeoutError:
                data = b""
            if data:
                if log:
                    log.write(data)
                    log.flush()
                seen = (seen + ANSI.sub(b"", data))[-200000:]
            if proc.poll() is not None:
                say(f"qemu exited with code {proc.returncode}")
                break

            if not sent_grub_key and stage == "grub" and GRUB_ENTRY.search(seen):
                # GRUB menu: pick the serial-console entry by its hotkey.
                conn.sendall(b"j")
                sent_grub_key = True
                say("GRUB menu seen, picked the serial console entry")
            if stage == "grub" and b"Install/Upgrade" in seen:
                say("TrueNAS installer menu reached")
                if not args.shell:
                    ok = True
                    break
                stage, stage_at = "menu", time.monotonic()
                time.sleep(2)
                conn.sendall(b"2")  # menu item 2 is "Shell"
                time.sleep(0.5)
                conn.sendall(b"\r")
            elif stage == "menu" and re.search(rb"[#$] *$", seen.rstrip(b"\r\n")[-200:] + b" ") \
                    and time.monotonic() - stage_at > 3:
                say("installer shell reached, checking the OpenHex files")
                seen = b""
                conn.sendall(SHELL_CHECK.encode())
                stage, stage_at = "check", time.monotonic()
            elif stage == "menu" and time.monotonic() - stage_at > 60:
                say("no shell prompt after picking Shell; pressing Enter")
                conn.sendall(b"\r")
                stage_at = time.monotonic()
            elif stage == "check":
                if b"OPENHEX-CHECK-OK" in seen:
                    say("OpenHex files present and the patched installer imports cleanly")
                    ok = True
                    break
                if b"Traceback" in seen or b"No such file or directory" in seen:
                    time.sleep(2)
                    try:
                        seen += ANSI.sub(b"", conn.recv(65536))
                    except OSError:
                        pass
                    say("the check failed")
                    break
                if time.monotonic() - stage_at > 120:
                    say("no answer to the check")
                    break
        else:
            print("boot-check: timed out", flush=True)
    finally:
        if conn is not None:
            conn.close()
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(10)
            except subprocess.TimeoutExpired:
                proc.kill()
        if log:
            log.close()
        shutil.rmtree(tmp, ignore_errors=True)

    if not ok:
        tail = seen[-4000:].decode("utf-8", "replace")
        print("boot-check: FAILED. Last serial output:\n" + tail, flush=True)
        sys.exit(1)
    print("boot-check: PASSED", flush=True)


if __name__ == "__main__":
    main()
