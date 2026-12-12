package codex

import (
	"fmt"
	"iter"
	"runtime"
	"strconv"
	"strings"
	"unicode"
)

type platform struct {
	name, version, arch string
	lsb                 string
	raspberryPi         bool
	files               iter.Seq2[releaseFile, string]
}

func platformInfo() string {
	p := platformDetails()
	if p.files != nil {
		p.name, p.version = p.linuxRelease()
	}
	arch := p.arch
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}
	return fmt.Sprintf("%s %s; %s", p.name, p.version, arch)
}

// Linux identification follows os_info 3.14.0, including its case-sensitive IDs.
type releaseFile struct {
	path, kind, prefix string
}

var linuxReleaseFiles = []releaseFile{
	{"/etc/os-release", "", ""},
	{"/etc/mariner-release", "Mariner", "CBL-Mariner"},
	{"/etc/centos-release", "CentOS", "release"},
	{"/etc/fedora-release", "Fedora", "release"},
	{"/etc/alpine-release", "Alpine", ""},
	{"/etc/redhat-release", "RedHatEnterprise", "release"},
}

func (p platform) linuxRelease() (string, string) {
	kind := lsbDistributors[prefixedWord(p.lsb, "Distributor ID:")]
	version := prefixedVersion(p.lsb, "Release:")
	if kind == "" {
		for file, data := range p.files {
			kind, version = file.release(data)
			if kind != "" {
				break
			}
		}
	} else if version == "rolling" {
		version = "Rolling Release"
	}
	if kind == "" {
		return "Linux", "Unknown"
	}
	if kind == "Debian" && p.raspberryPi {
		kind = "Raspbian"
	}
	if display := linuxNames[kind]; display != "" {
		kind = display
	}
	return kind, platformVersion(version)
}

func (f releaseFile) release(data string) (string, string) {
	if f.kind == "" {
		return osReleaseIDs[releaseKey(data, "ID")], releaseKey(data, "VERSION_ID")
	}
	if f.prefix == "" {
		return f.kind, strings.TrimSpace(data)
	}
	return f.kind, prefixedVersion(data, f.prefix)
}

func prefixedWord(data, prefix string) string {
	_, tail, _ := strings.Cut(data, prefix)
	tail = strings.TrimLeftFunc(tail, unicode.IsSpace)
	if i := strings.IndexFunc(tail, unicode.IsSpace); i >= 0 {
		return tail[:i]
	}
	return tail
}

func prefixedVersion(data, prefix string) string {
	word := prefixedWord(data, prefix)
	if strings.HasPrefix(word, ".") || strings.HasSuffix(word, ".") {
		return ""
	}
	return word
}

func releaseKey(data, key string) string {
	for line := range strings.SplitSeq(data, "\n") {
		if value, ok := strings.CutPrefix(line, key+"="); ok {
			return strings.TrimFunc(value, func(r rune) bool { return r == '"' || unicode.IsSpace(r) })
		}
	}
	return ""
}

// os_info pads numeric releases to three components and preserves custom versions.
func platformVersion(version string) string {
	if version == "" {
		return "Unknown"
	}
	var parts [3]uint64
	for i, part := range strings.Split(strings.TrimSuffix(strings.TrimSpace(version), "."), ".") {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil || i >= len(parts) {
			return version
		}
		parts[i] = n
	}
	return fmt.Sprintf("%d.%d.%d", parts[0], parts[1], parts[2])
}

var lsbDistributors = map[string]string{
	"Alpaquita":              "Alpaquita",
	"Amazon":                 "Amazon",
	"AmazonAMI":              "Amazon",
	"AOSC":                   "AOSC",
	"Arch":                   "Arch",
	"Artix":                  "Artix",
	"Bluefin":                "Bluefin",
	"cachyos":                "CachyOS",
	"CentOS":                 "CentOS",
	"Debian":                 "Debian",
	"Elementary":             "Elementary",
	"EndeavourOS":            "EndeavourOS",
	"Fedora":                 "Fedora",
	"Garuda":                 "Garuda",
	"Gentoo":                 "Gentoo",
	"Kali":                   "Kali",
	"Linuxmint":              "Mint",
	"MaboxLinux":             "Mabox",
	"ManjaroLinux":           "Manjaro",
	"Manjaro-ARM":            "Manjaro",
	"Mariner":                "Mariner",
	"NixOS":                  "NixOS",
	"NobaraLinux":            "Nobara",
	"Uos":                    "Uos",
	"OpenCloudOS":            "OpenCloudOS",
	"openEuler":              "openEuler",
	"openSUSE":               "openSUSE",
	"OracleServer":           "OracleLinux",
	"Pika":                   "PikaOS",
	"Pop":                    "Pop",
	"Raspbian":               "Raspbian",
	"RedHatEnterprise":       "RedHatEnterprise",
	"RedHatEnterpriseServer": "RedHatEnterprise",
	"Solus":                  "Solus",
	"SUSE":                   "SUSE",
	"Ubuntu":                 "Ubuntu",
	"UltramarineLinux":       "Ultramarine",
	"VoidLinux":              "Void",
	"Zorin":                  "Zorin",
}

var osReleaseIDs = map[string]string{
	"almalinux":           "AlmaLinux",
	"alpaquita":           "Alpaquita",
	"alpine":              "Alpine",
	"altlinux":            "ALTLinux",
	"amzn":                "Amazon",
	"aosc":                "AOSC",
	"arch":                "Arch",
	"archarm":             "Arch",
	"artix":               "Artix",
	"bluefin":             "Bluefin",
	"cachyos":             "CachyOS",
	"centos":              "CentOS",
	"debian":              "Debian",
	"elementary":          "Elementary",
	"fedora":              "Fedora",
	"instantos":           "InstantOS",
	"kali":                "Kali",
	"manjaro-arm":         "Manjaro",
	"linuxmint":           "Mint",
	"mariner":             "Mariner",
	"nixos":               "NixOS",
	"nobara":              "Nobara",
	"Uos":                 "Uos",
	"opencloudos":         "OpenCloudOS",
	"openEuler":           "openEuler",
	"ol":                  "OracleLinux",
	"opensuse":            "openSUSE",
	"opensuse-leap":       "openSUSE",
	"opensuse-microos":    "openSUSE",
	"opensuse-tumbleweed": "openSUSE",
	"pika":                "PikaOS",
	"rhel":                "RedHatEnterprise",
	"rocky":               "RockyLinux",
	"sled":                "SUSE",
	"sles":                "SUSE",
	"sles_sap":            "SUSE",
	"ubuntu":              "Ubuntu",
	"ultramarine":         "Ultramarine",
	"void":                "Void",
	"zorin":               "Zorin",
}

var linuxNames = map[string]string{
	"Alpaquita":        "Alpaquita Linux",
	"Alpine":           "Alpine Linux",
	"ALTLinux":         "ALT Linux",
	"Amazon":           "Amazon Linux AMI",
	"AOSC":             "AOSC OS",
	"Arch":             "Arch Linux",
	"Bluefin":          "Bluefin",
	"CachyOS":          "CachyOS Linux",
	"Artix":            "Artix Linux",
	"Elementary":       "Elementary OS",
	"Garuda":           "Garuda Linux",
	"Gentoo":           "Gentoo Linux",
	"InstantOS":        "instantOS",
	"Kali":             "Kali Linux",
	"Mint":             "Linux Mint",
	"Nobara":           "Nobara Linux",
	"openEuler":        "EulerOS",
	"OracleLinux":      "Oracle Linux",
	"PikaOS":           "PikaOS",
	"Pop":              "Pop!_OS",
	"Raspbian":         "Raspberry Pi OS",
	"RedHatEnterprise": "Red Hat Enterprise Linux",
	"RockyLinux":       "Rocky Linux",
	"SUSE":             "SUSE Linux Enterprise Server",
	"Ultramarine":      "Ultramarine Linux",
	"Uos":              "UOS",
	"Void":             "Void Linux",
	"Zorin":            "Zorin OS",
}
