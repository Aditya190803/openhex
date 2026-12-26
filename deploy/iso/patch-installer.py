#!/usr/bin/env python3
"""Add OpenHex to the TrueNAS installer inside an unpacked TrueNAS live root.

    python3 -I patch-installer.py <unpacked live root>

Called by build-iso.sh. Three small changes to TrueNAS's own installer
(github.com/truenas/truenas-installer), everything else stays as it is:

1. install.py: the installer already hands an SQL snippet to TrueNAS's
   `truenas_install`, which runs it against the new system's configuration
   database (it is how the serial console setting is saved). We append one
   INSERT that registers a TrueNAS init script (POSTINIT, type COMMAND):
   `sh /data/openhex/openhex-start.sh`. This covers the console installer
   and the installer's network API alike.
   (The OpenHex files themselves need no patch: on a fresh install,
   truenas_install copies the live system's /data into the new /data.)
2. installer_menu.py: always ask for the truenas_admin password, as the
   installer already does for vendored builds. OpenHex signs in with that
   account; the "Configure using Web UI" choice would leave no password and
   only TrueNAS's own web interface can set the first one.
3. installer_menu.py: the "Installation Succeeded" message says where to open
   OpenHex after the reboot.

Every change must match exactly once, or the build stops: a changed
upstream installer has to be looked at, not patched blindly.
"""

import glob
import os
import sys

PORT = 8080
START_COMMAND = "sh /data/openhex/openhex-start.sh"

MODULE = f'''"""OpenHex additions to the TrueNAS installer.

Added by OpenHex's deploy/iso/build-iso.sh (https://github.com/Aditya190803/openhex).
This image is TrueNAS with OpenHex added; see /OPENHEX-README.txt on the ISO.
"""

__all__ = ["OPENHEX_FINISH", "with_openhex_sql"]

# Registers a TrueNAS init script that starts OpenHex late in every boot.
# Same row as `midclt call initshutdownscript.create` would store
# (table tasks_initshutdown, prefix ini_, type and when stored in lower case).
OPENHEX_SQL = (
    "INSERT INTO tasks_initshutdown "
    "(ini_type, ini_command, ini_script, ini_when, ini_enabled, ini_timeout, ini_comment) "
    "VALUES ('command', '{START_COMMAND}', '', 'postinit', 1, 60, 'OpenHex web interface');"
)

# The installer sizes its message box by the number of line breaks (inner width
# 56), so wrap here: a longer line would hide the rest of the text.
OPENHEX_FINISH = (
    "After it restarts, finish setting up in OpenHex. In a\\n"
    "web browser on your network, open:\\n\\n"
    "  https://<this system's address>:{PORT}\\n\\n"
    "The console shows this system's address. Sign in as\\n"
    "truenas_admin with the password you just chose."
)


def with_openhex_sql(sql):
    return (sql or "") + OPENHEX_SQL
'''

PATCHES = {
    "install.py": [
        (
            "from .utils import get_partitions, run\n",
            "from .utils import get_partitions, run\nfrom .openhex import with_openhex_sql\n",
        ),
        (
            '"sql": sql,',
            '"sql": with_openhex_sql(sql),',
        ),
    ],
    "installer_menu.py": [
        (
            "from .install import install\n",
            "from .install import install\nfrom .openhex import OPENHEX_FINISH\n",
        ),
        (
            (
                '        if vendor == "HexOS":\n'
                '            authentication_method = await self._authentication_truenas_admin()\n'
            ),
            (
                '        if True:  # OpenHex: always set the truenas_admin password (OpenHex signs in with it)\n'
                '            authentication_method = await self._authentication_truenas_admin()\n'
                '            if authentication_method is False:\n'
                '                return False\n'
            ),
        ),
        (
            '"Please reboot and remove the installation media."',
            '"Please reboot and remove the installation media.\\n\\n" + OPENHEX_FINISH',
        ),
    ],
}


def find_package(root):
    found = sorted({
        os.path.realpath(p)
        for p in glob.glob(os.path.join(root, "usr/lib/python3*/dist-packages/truenas_installer"))
        if os.path.isfile(os.path.join(p, "install.py"))
    })
    if len(found) != 1:
        sys.exit(f"patch-installer: expected one truenas_installer package under {root}, found {found}")
    return found[0]


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    pkg = find_package(sys.argv[1])

    if os.path.exists(os.path.join(pkg, "openhex.py")):
        sys.exit(f"patch-installer: {pkg} is already patched")

    for name, changes in PATCHES.items():
        path = os.path.join(pkg, name)
        with open(path, encoding="utf-8") as f:
            text = f.read()
        for old, new in changes:
            count = text.count(old)
            if count != 1:
                sys.exit(
                    f"patch-installer: expected {old!r} exactly once in {name}, found it {count} times. "
                    "The TrueNAS installer changed; update deploy/iso/patch-installer.py."
                )
            text = text.replace(old, new)
        st = os.stat(path)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        os.chmod(path, st.st_mode)
        print(f"patched {os.path.relpath(path, sys.argv[1])}")

    module = os.path.join(pkg, "openhex.py")
    with open(module, "w", encoding="utf-8") as f:
        f.write(MODULE)
    os.chmod(module, 0o644)
    print(f"added {os.path.relpath(module, sys.argv[1])}")

    # Catch syntax slips now rather than on the installer's screen (compiled in
    # memory, so no .pyc for this build machine's Python lands in the image).
    for name in ("openhex.py", *PATCHES):
        path = os.path.join(pkg, name)
        with open(path, encoding="utf-8") as f:
            compile(f.read(), path, "exec")


if __name__ == "__main__":
    main()
