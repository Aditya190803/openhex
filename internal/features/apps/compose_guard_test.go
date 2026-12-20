package apps

import "testing"

func TestValidateComposeHostPaths(t *testing.T) {
	ok := []string{
		"services:\n  web:\n    image: nginx:1.27\n    volumes:\n      - /mnt/tank/Photos:/photos:ro\n      - ./config:/config\n      - cache:/cache\n      - /data\n",
		// Container-side paths, environment values and devices are not host folders.
		"services:\n  web:\n    image: x\n    environment:\n      PATH: /usr/local/bin:/usr/bin\n      - LD=/lib:/usr/lib\n    devices:\n      - /dev/dri:/dev/dri\n    command: [\"/bin/sh\", \"-c\", \"a:b\"]\n    volumes:\n      - /mnt/tank/app:/etc/app\n",
		// The Docker socket is allowed (Portainer, Dockge).
		"services:\n  p:\n    image: portainer\n    volumes:\n      - /var/run/docker.sock:/var/run/docker.sock\n",
		// A list at the same indent as its key, and a long-syntax entry.
		"services:\n  a:\n    image: x\n    volumes:\n    - type: bind\n      source: /mnt/tank/a\n      target: /a\n",
		"services:\n  a:\n    image: x\n    volumes: [/mnt/tank/a:/a, \"b:/b\"]\n",
		"services:\n  a:\n    image: x\n    volumes:\n      - ${DATA:-/mnt/tank/a}:/a\n",
	}
	for _, in := range ok {
		if msg := ValidateCompose(in); msg != "" {
			t.Errorf("refused %q: %s", in, msg)
		}
	}
	bad := map[string]string{
		"real ix-apps path":   "services:\n  a:\n    image: x\n    volumes:\n      - /mnt/.ix-apps:/x\n",
		"ix-apps child":       "services:\n  a:\n    image: x\n    volumes:\n      - /mnt/.ix-apps/app_configs:/x\n",
		"old ix-apps":         "services:\n  a:\n    volumes: [/mnt/tank/ix-apps:/x]\n",
		"etc":                 "services:\n  a:\n    image: x\n    volumes:\n      - /etc:/host-etc:ro\n",
		"root":                "services:\n  a:\n    image: x\n    volumes:\n      - /:/host\n",
		"all of mnt":          "services:\n  a:\n    image: x\n    volumes:\n      - /mnt:/mnt\n",
		"settings database":   "services:\n  a:\n    image: x\n    volumes:\n      - /data/freenas-v1.db:/db\n",
		"unclean path":        "services:\n  a:\n    image: x\n    volumes:\n      - /mnt/tank/../../etc:/x\n",
		"quoted":              "services:\n  a:\n    image: x\n    volumes:\n      - \"/root/.ssh:/keys\"\n",
		"home":                "services:\n  a:\n    image: x\n    volumes:\n      - ~/.ssh:/keys\n",
		"long syntax":         "services:\n  a:\n    image: x\n    volumes:\n      - type: bind\n        source: /etc\n        target: /x\n",
		"item source":         "services:\n  a:\n    image: x\n    volumes:\n      - source: /boot\n        target: /x\n",
		"flow mapping":        "services:\n  a:\n    image: x\n    volumes:\n      - {type: bind, source: /var/lib, target: /x}\n",
		"flow sequence":       "services:\n  a:\n    image: x\n    volumes: [\"/mnt/tank/a:/a\", '/usr:/u']\n",
		"multi-line flow":     "services:\n  a:\n    image: x\n    volumes: [\n      /mnt/tank/a:/a,\n      /sys:/s\n    ]\n",
		"variable default":    "services:\n  a:\n    image: x\n    volumes:\n      - ${HOST:-/etc}:/x\n",
		"named volume device": "services:\n  a:\n    image: x\nvolumes:\n  v:\n    driver_opts:\n      type: none\n      o: bind\n      device: /etc\n",
		"config file":         "services:\n  a:\n    image: x\nconfigs:\n  c:\n    file: /etc/shadow\n",
		"comment after":       "services:\n  a:\n    image: x\n    volumes:\n      - /proc:/p # metrics\n",
	}
	for name, in := range bad {
		if ValidateCompose(in) == "" {
			t.Errorf("%s: allowed %q", name, in)
		}
	}
	// The message names the folder and points to shared folders.
	if msg := ValidateCompose(bad["etc"]); msg != "Apps cannot use /etc on the NAS itself: it belongs to TrueNAS. Use one of your shared folders under /mnt instead." {
		t.Errorf("message: %q", msg)
	}
	if msg := ValidateCompose(bad["real ix-apps path"]); msg != "Apps cannot use TrueNAS's own ix-apps folder. Use one of your shared folders instead." {
		t.Errorf("ix-apps message: %q", msg)
	}
}
