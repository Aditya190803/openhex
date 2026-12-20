OpenHex installer image
=======================

This image is the official TrueNAS installer image with OpenHex added. It is
not made, checked or supported by iXsystems (the makers of TrueNAS).

What was changed, and nothing else:

  * /live/filesystem.squashfs (the installer's own live system) gained:
      - /data/openhex/openhex            the OpenHex program (static binary)
      - /data/openhex/openhex-start.sh   starts OpenHex at boot
      - /data/openhex/openhex.env        OpenHex settings
      - /data/openhex/OPENHEX-README.txt this file
      - truenas_installer/openhex.py     and three small edits to the
        installer (install.py, installer_menu.py): register a TrueNAS init
        script that runs "sh /data/openhex/openhex-start.sh" after boot,
        always ask for the truenas_admin password, and say where to open
        OpenHex when the installation is done.
  * This file was added at the top of the image.

The TrueNAS system that gets installed (TrueNAS-SCALE.update / TrueNAS.update)
is byte-for-byte the official one. The TrueNAS installer copies the live
system's /data into the new system, which is how OpenHex gets there.

After installing, open https://<the address shown on the console>:8080 and
sign in as truenas_admin. TrueNAS's own web interface stays on ports 80/443.

Licences
--------
TrueNAS and its installer are free software from iXsystems, Inc., under the
GNU General Public License version 3 (scale-build), the GNU Lesser General
Public License version 3 (middleware) and other free licences, including
those of the Debian packages it contains. Their notices
are kept unchanged in this image (for example /usr/share/doc/*/copyright in
the live system and the installed system). Source code:
  https://github.com/truenas  (scale-build, middleware, truenas-installer, ...)

The three installer edits listed above are made by deploy/iso/patch-installer.py
in the OpenHex repository and are offered under the same licence as the
truenas-installer files they change.

OpenHex is under the MIT licence:
  https://github.com/Aditya190803/openhex

TrueNAS is a trademark of iXsystems, Inc. OpenHex is not affiliated with
iXsystems.
