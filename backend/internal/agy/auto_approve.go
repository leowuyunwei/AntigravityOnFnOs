package agy

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/fsapi"
)

type safeApproveInput struct {
	Title      string
	Kind       string
	RawInput   json.RawMessage
	Locations    []string
	Workspace    string
	NoWorkspace  bool
	ScopedRoot   string
	ExtraDirs    []string
	ExtraBlocked []string
	DataDir      string
}

type safeApproveDecision struct {
	Allowed bool
	Reason  string
}

type shellSegment struct {
	text          string
	pipedFromPrev bool
}

type shellToken struct {
	value           string
	hasUnescapedVar bool
}

const maxShellEvalDepth = 6

var (
	volMountRe      = regexp.MustCompile(`^/vol\d+$`)
	volSysDirRe     = regexp.MustCompile(`^/vol\d+/@(?:system|appcenter|docker)(?:/|$)`)
	volAppDataDirRe = regexp.MustCompile(`^/vol\d+/@appdata(?:/|$)`)
	devBlockRe      = regexp.MustCompile(`^/dev/(?:sd|nvme|hd|vd|md|dm-|mapper/|loop|disk/|mem$|kmem$|port$)`)
	forkBombRe      = regexp.MustCompile(`:\s*\(\s*\)\s*\{.*\|.*&`)
	titleRiskRe     = regexp.MustCompile(`\b(?:reboot|shutdown|poweroff|systemctl|sudo|mkfs|fdisk|iptables|docker|format|kill)\b`)
	runCmdPrefixRe  = regexp.MustCompile(`(?i)^(?:run command|execute(?: command)?|command):\s*(.+)$`)
	envAssignRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	redirectPrefixRe = regexp.MustCompile(`^(?:\d+|&)?(?:>>|>\||>)(.*)$`)
)

var blockedSystemCommands = map[string]bool{
	// Privilege / users / namespaces
	"sudo": true, "su": true, "doas": true, "pkexec": true, "visudo": true,
	"passwd": true, "chpasswd": true, "useradd": true, "userdel": true, "usermod": true,
	"groupadd": true, "groupdel": true, "groupmod": true, "adduser": true, "deluser": true,
	"gpasswd": true, "newgrp": true, "login": true, "chroot": true, "nsenter": true,
	"unshare": true, "setcap": true, "capsh": true,
	// Power / boot / kernel
	"shutdown": true, "reboot": true, "poweroff": true, "halt": true, "init": true,
	"telinit": true, "kexec": true, "sysctl": true, "modprobe": true, "insmod": true,
	"rmmod": true, "depmod": true, "grub-install": true, "update-grub": true,
	"update-initramfs": true, "efibootmgr": true, "flashrom": true,
	// Services / cron / OS packages / fnOS apps
	"systemctl": true, "service": true, "chkconfig": true, "rc-service": true,
	"rc-update": true, "supervisorctl": true, "launchctl": true, "crontab": true,
	"at": true, "atrm": true, "batch": true, "anacron": true, "systemd-run": true,
	"hostnamectl": true, "timedatectl": true, "localectl": true, "loginctl": true,
	"appcenter-cli": true, "dpkg": true, "apt": true, "apt-get": true, "aptitude": true,
	"rpm": true, "yum": true, "dnf": true, "pacman": true, "apk": true, "snap": true,
	"flatpak": true,
	// Disk / partition / FS / RAID / LVM / mount
	"mkfs": true, "mke2fs": true, "mkswap": true, "swapon": true, "swapoff": true,
	"fdisk": true, "sfdisk": true, "cfdisk": true, "parted": true, "gdisk": true,
	"sgdisk": true, "wipefs": true, "blkdiscard": true, "hdparm": true, "nvme": true,
	"mdadm": true, "lvm": true, "pvcreate": true, "pvremove": true, "vgcreate": true,
	"vgremove": true, "lvcreate": true, "lvremove": true, "lvextend": true,
	"lvreduce": true, "btrfs": true, "zpool": true, "zfs": true, "fsck": true,
	"e2fsck": true, "xfs_repair": true, "tune2fs": true, "resize2fs": true,
	"losetup": true, "cryptsetup": true, "dmsetup": true, "mount": true, "umount": true,
	"dd": true, "shred": true, "badblocks": true, "smartctl": true,
	// Process killing
	"kill": true, "killall": true, "pkill": true, "fuser": true, "renice": true,
	"prlimit": true,
	// Network / firewall / VPN / SSH / time
	"iptables": true, "ip6tables": true, "nft": true, "ufw": true, "firewall-cmd": true,
	"ebtables": true, "arptables": true, "ip": true, "ifconfig": true, "route": true,
	"brctl": true, "nmcli": true, "netplan": true, "ethtool": true, "tc": true,
	"iw": true, "iwconfig": true, "wpa_supplicant": true, "dhclient": true,
	"dhcpcd": true, "resolvectl": true, "hwclock": true, "ntpdate": true, "wg": true,
	"wg-quick": true, "tailscale": true, "zerotier-cli": true, "sshd": true,
	"ssh-keygen": true,
	// Containers / VMs
	"docker": true, "docker-compose": true, "podman": true, "ctr": true, "nerdctl": true,
	"crictl": true, "kubectl": true, "virsh": true, "vboxmanage": true,
	// Ownership / ACL / chattr
	"chown": true, "chgrp": true, "chattr": true, "setfacl": true,
}

var blockedCommandPrefixes = []string{
	"mkfs.", "fsck.", "qemu-system-", "iptables-", "ip6tables-",
}

var hardSystemWritePrefixes = []string{
	"/etc", "/boot", "/dev", "/proc", "/sys", "/run",
	"/bin", "/sbin", "/usr", "/lib", "/lib64", "/lib32",
	"/var/lib", "/var/run", "/var/apps", "/opt", "/root", "/srv",
}

var sensitiveReadPrefixes = []string{
	"/etc/shadow", "/etc/sudoers", "/etc/gshadow", "/root", "/proc/1", "/sys",
}

var appConfigNames = map[string]bool{
	"config.json":         true,
	"sessions.json":       true,
	"qqbot.json":          true,
	"qqbot_state.json":    true,
	"wechat.json":         true,
	"wechat-state.json":   true,
	"telegram.json":       true,
	"telegram-state.json": true,
}

var downloaderCommands = map[string]bool{
	"curl": true, "wget": true, "fetch": true, "nc": true,
	"ncat": true, "socat": true, "lynx": true, "http": true,
}

var interpreterCommands = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ash": true,
	"ksh": true, "fish": true, "python": true, "python3": true,
	"perl": true, "ruby": true, "php": true, "node": true, "eval": true,
}

var shellRunnerCommands = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ash": true, "ksh": true,
}

var inlineScriptRunners = map[string]bool{
	"python": true, "python3": true, "node": true, "perl": true, "ruby": true, "php": true,
}

var inlineScriptDangerTerms = []string{
	"systemctl", "shutdown", "reboot", "poweroff", "mkfs", "fdisk",
	"iptables", "appcenter-cli", "/etc/passwd", "/etc/shadow",
	"/etc/fstab", "/etc/sudoers", "/dev/sd", "/dev/nvme", "/usr/trim",
}

func evaluateSafeAutoApprove(in safeApproveInput) safeApproveDecision {
	var rawMap map[string]any
	if len(in.RawInput) > 0 {
		_ = json.Unmarshal(in.RawInput, &rawMap)
	}

	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	cmdStr := extractCommandFromRawInput(rawMap, kind, in.Title)
	paths := extractPathsFromRequest(rawMap, in.Locations)

	if in.NoWorkspace {
		if cmdStr != "" || kind == "execute" {
			return safeApproveDecision{
				Allowed: false,
				Reason:  "当前为无工作区纯对话模式，禁止自动执行本地命令；如需操作文件请切换到 Work 工作模式",
			}
		}
		if kind == "edit" || kind == "write" || kind == "delete" || kind == "move" {
			return safeApproveDecision{
				Allowed: false,
				Reason:  "当前为无工作区纯对话模式，禁止自动修改或删除本地文件；如需处理文件请切换到 Work 工作模式",
			}
		}
		if len(paths) > 0 {
			for _, p := range paths {
				clean, isAbs := normalizeAbsPath(p, in.Workspace)
				if !isAbs || isAppConfigPath(clean, in.DataDir) || len(in.ExtraDirs) == 0 || !isWithinAny(clean, in.ExtraDirs) {
					return safeApproveDecision{
						Allowed: false,
						Reason:  "当前为无工作区纯对话模式，仅允许读取本轮上传的附件；如需访问 NAS 文件夹请切换到 Work 工作模式",
					}
				}
			}
			return safeApproveDecision{Allowed: true}
		}
		if kind == "read" {
			return safeApproveDecision{
				Allowed: false,
				Reason:  "当前为无工作区纯对话模式，不允许访问本地目录",
			}
		}
		switch kind {
		case "search", "fetch", "think":
			return safeApproveDecision{Allowed: true}
		default:
			return safeApproveDecision{
				Allowed: false,
				Reason:  "当前为无工作区纯对话模式，该操作需你手动确认",
			}
		}
	}

	if cmdStr != "" || kind == "execute" {
		if cmdStr == "" {
			return safeApproveDecision{Allowed: false, Reason: "无法解析待执行的命令内容，需人工确认"}
		}
		return evaluateShellCommand(cmdStr, in, 0)
	}

	switch kind {
	case "read", "search", "fetch", "think":
		for _, p := range paths {
			if d := checkReadPath(p, in); !d.Allowed {
				return d
			}
		}
		return safeApproveDecision{Allowed: true}
	}

	if kind == "edit" || kind == "write" || kind == "delete" || kind == "move" || len(paths) > 0 {
		if kind == "delete" && len(paths) == 0 {
			return safeApproveDecision{Allowed: false, Reason: "删除操作缺少明确路径，需人工确认"}
		}
		isDeleteOrMove := kind == "delete" || kind == "move"
		for _, p := range paths {
			if d := checkWritePath(p, in, isDeleteOrMove); !d.Allowed {
				return d
			}
		}
		return safeApproveDecision{Allowed: true}
	}

	if titleRiskRe.MatchString(strings.ToLower(in.Title)) {
		return safeApproveDecision{Allowed: false, Reason: "操作标题涉及系统敏感指令，需人工确认"}
	}
	return safeApproveDecision{Allowed: true}
}

func extractCommandFromRawInput(rawMap map[string]any, kind, title string) string {
	if rawMap != nil {
		for _, key := range []string{"command", "CommandLine", "cmd", "script", "shell_command"} {
			if s, ok := rawMap[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		for _, key := range []string{"argv", "args"} {
			if arr, ok := rawMap[key].([]any); ok && len(arr) > 0 {
				var parts []string
				for _, item := range arr {
					if s, ok := item.(string); ok {
						parts = append(parts, s)
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, " ")
				}
			}
		}
	}
	if kind == "execute" {
		if m := runCmdPrefixRe.FindStringSubmatch(strings.TrimSpace(title)); len(m) == 2 {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

func extractPathsFromRequest(rawMap map[string]any, locations []string) []string {
	var paths []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		paths = append(paths, s)
	}
	for _, loc := range locations {
		add(loc)
	}
	if rawMap != nil {
		for _, key := range []string{
			"path", "Path", "file_path", "filePath", "TargetFile",
			"target_path", "destination", "dest", "source", "src",
			"directory", "Directory", "SearchPath",
		} {
			if s, ok := rawMap[key].(string); ok {
				add(s)
			}
		}
	}
	return paths
}

func evaluateShellCommand(cmdStr string, in safeApproveInput, depth int) safeApproveDecision {
	if depth > maxShellEvalDepth {
		return safeApproveDecision{Allowed: false, Reason: "命令嵌套层级过深，需人工确认"}
	}
	trimmed := strings.TrimSpace(cmdStr)
	if trimmed == "" {
		return safeApproveDecision{Allowed: false, Reason: "命令内容为空，需人工确认"}
	}
	if forkBombRe.MatchString(trimmed) {
		return safeApproveDecision{Allowed: false, Reason: "检测到异常进程炸弹模式，需人工确认"}
	}

	segments, subshells := splitShellCommand(trimmed)
	for _, sub := range subshells {
		if d := evaluateShellCommand(sub, in, depth+1); !d.Allowed {
			return d
		}
	}

	pipeHasUntrustedSource := false
	for _, seg := range segments {
		if !seg.pipedFromPrev {
			pipeHasUntrustedSource = false
		}

		tokens, redirects := tokenizeShellSegment(seg.text)
		for _, redir := range redirects {
			if isSafeRedirectTarget(redir) {
				continue
			}
			if d := checkWritePath(redir, in, false); !d.Allowed {
				return safeApproveDecision{Allowed: false, Reason: "重定向写入目标受保护：" + d.Reason}
			}
		}

		if len(tokens) == 0 {
			continue
		}

		argv, viaXargs := unwrapShellCommand(tokens)
		if len(argv) == 0 {
			continue
		}

		rawCmd := argv[0].value
		base := strings.ToLower(filepath.Base(rawCmd))

		if base == "eval" {
			return safeApproveDecision{Allowed: false, Reason: "检测到动态 eval 执行，需人工确认"}
		}

		if pipeHasUntrustedSource && interpreterCommands[base] {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准将下载或解码内容直接交给脚本解释器执行"}
		}

		if downloaderCommands[base] {
			pipeHasUntrustedSource = true
		} else if base == "base64" {
			for _, tok := range argv[1:] {
				if tok.value == "-d" || tok.value == "--decode" || (strings.HasPrefix(tok.value, "-") && !strings.HasPrefix(tok.value, "--") && strings.Contains(tok.value[1:], "d")) {
					pipeHasUntrustedSource = true
					break
				}
			}
		}

		if shellRunnerCommands[base] {
			if scriptArg, ok := findShellDashCArg(argv[1:]); ok {
				if d := evaluateShellCommand(scriptArg, in, depth+1); !d.Allowed {
					return d
				}
			}
		}

		if isBlockedSystemCommand(base) {
			return safeApproveDecision{
				Allowed: false,
				Reason:  fmt.Sprintf("命令 %s 可能影响系统运行，需人工确认", base),
			}
		}

		for _, blocked := range in.ExtraBlocked {
			b := strings.ToLower(strings.TrimSpace(filepath.Base(blocked)))
			if b != "" && base == b {
				return safeApproveDecision{
					Allowed: false,
					Reason:  fmt.Sprintf("命令 %s 已被管理员加入自动批准拦截名单，需人工确认", base),
				}
			}
		}

		if d := evaluateSpecialCommand(base, argv[1:], viaXargs, in, depth); !d.Allowed {
			return d
		}

		for _, tok := range argv[1:] {
			if d := checkGeneralArgPath(tok.value, in); !d.Allowed {
				return d
			}
		}
	}

	return safeApproveDecision{Allowed: true}
}

func isBlockedSystemCommand(base string) bool {
	if blockedSystemCommands[base] {
		return true
	}
	for _, prefix := range blockedCommandPrefixes {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	return false
}

func evaluateSpecialCommand(base string, args []shellToken, viaXargs bool, in safeApproveInput, depth int) safeApproveDecision {
	switch base {
	case "dmesg":
		for _, a := range args {
			if a.value == "-c" || a.value == "-C" || a.value == "--clear" || a.value == "--read-clear" {
				return safeApproveDecision{Allowed: false, Reason: "禁止自动批准清空系统日志 (dmesg)"}
			}
		}

	case "tee":
		for _, a := range args {
			if a.value == "--" || strings.HasPrefix(a.value, "-") {
				continue
			}
			if isSafeRedirectTarget(a.value) {
				continue
			}
			if d := checkWritePath(a.value, in, false); !d.Allowed {
				return d
			}
		}

	case "rm", "rmdir", "unlink":
		recursive := false
		afterDashDash := false
		for _, a := range args {
			if !afterDashDash && a.value == "--" {
				afterDashDash = true
				continue
			}
			if !afterDashDash && strings.HasPrefix(a.value, "-") {
				if a.value == "--no-preserve-root" {
					return safeApproveDecision{Allowed: false, Reason: "检测到 --no-preserve-root 高危删除选项，需人工确认"}
				}
				if a.value == "--recursive" || (!strings.HasPrefix(a.value, "--") && strings.ContainsAny(a.value[1:], "rR")) {
					recursive = true
				}
				continue
			}
			if a.hasUnescapedVar || strings.ContainsAny(a.value, "$`") {
				return safeApproveDecision{Allowed: false, Reason: "删除路径包含未展开的变量，需人工确认"}
			}
			if d := checkDeleteTarget(a.value, in); !d.Allowed {
				return d
			}
		}
		if viaXargs && recursive {
			return safeApproveDecision{Allowed: false, Reason: "xargs 递归删除存在高风险，需人工确认"}
		}

	case "chmod":
		afterDashDash := false
		modeSeen := false
		for _, a := range args {
			if !afterDashDash && a.value == "--" {
				afterDashDash = true
				continue
			}
			if !afterDashDash && strings.HasPrefix(a.value, "-") {
				if a.value == "--recursive" || (!strings.HasPrefix(a.value, "--") && strings.ContainsAny(a.value[1:], "R")) {
					return safeApproveDecision{Allowed: false, Reason: "禁止自动批准递归修改权限 (chmod -R)"}
				}
				continue
			}
			if !modeSeen {
				modeSeen = true
				if isDangerousChmodMode(a.value) {
					return safeApproveDecision{Allowed: false, Reason: "禁止自动批准设置 SUID/SGID 特殊权限"}
				}
				continue
			}
			if d := checkWritePath(a.value, in, false); !d.Allowed {
				return d
			}
		}

	case "mv", "cp", "ln", "truncate", "rsync", "install":
		afterDashDash := false
		blockRoot := base == "mv" || base == "truncate"
		for _, a := range args {
			if !afterDashDash && a.value == "--" {
				afterDashDash = true
				continue
			}
			if !afterDashDash && strings.HasPrefix(a.value, "-") {
				continue
			}
			if strings.Contains(a.value, ":") && base == "rsync" {
				continue
			}
			cleanCheck := a.value
			hasGlob := strings.ContainsAny(cleanCheck, "*?[]")
			if hasGlob {
				cleanCheck = stripGlobBase(cleanCheck)
			}
			if d := checkWritePath(cleanCheck, in, blockRoot && !hasGlob); !d.Allowed {
				return d
			}
		}

	case "tar", "unzip", "7z":
		for i := 0; i < len(args); i++ {
			v := args[i].value
			var dir string
			switch {
			case v == "-C" || v == "--directory" || v == "-d":
				if i+1 < len(args) {
					dir = args[i+1].value
					i++
				}
			case strings.HasPrefix(v, "--directory="):
				dir = strings.TrimPrefix(v, "--directory=")
			case base == "tar" && strings.HasPrefix(v, "-C") && len(v) > 2:
				dir = strings.TrimPrefix(v, "-C")
			case base == "unzip" && strings.HasPrefix(v, "-d") && len(v) > 2:
				dir = strings.TrimPrefix(v, "-d")
			case base == "7z" && strings.HasPrefix(v, "-o") && len(v) > 2:
				dir = strings.TrimPrefix(v, "-o")
			}
			if dir != "" {
				if d := checkWritePath(dir, in, false); !d.Allowed {
					return d
				}
			}
		}

	case "curl", "wget":
		for i := 0; i < len(args); i++ {
			v := args[i].value
			var target string
			switch {
			case base == "curl" && (v == "-o" || v == "--output" || v == "--output-dir"):
				if i+1 < len(args) {
					target = args[i+1].value
					i++
				}
			case base == "curl" && strings.HasPrefix(v, "--output="):
				target = strings.TrimPrefix(v, "--output=")
			case base == "curl" && strings.HasPrefix(v, "--output-dir="):
				target = strings.TrimPrefix(v, "--output-dir=")
			case base == "wget" && (v == "-O" || v == "--output-document" || v == "-P" || v == "--directory-prefix"):
				if i+1 < len(args) {
					target = args[i+1].value
					i++
				}
			case base == "wget" && strings.HasPrefix(v, "--output-document="):
				target = strings.TrimPrefix(v, "--output-document=")
			case base == "wget" && strings.HasPrefix(v, "--directory-prefix="):
				target = strings.TrimPrefix(v, "--directory-prefix=")
			case strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "--") && len(v) >= 2:
				if val, consumesNext, matched := extractDownloadShortFlagTarget(base, v); matched {
					if consumesNext {
						if i+1 < len(args) {
							target = args[i+1].value
							i++
						}
					} else {
						target = val
					}
				}
			}
			if target != "" && target != "-" {
				if d := checkWritePath(target, in, false); !d.Allowed {
					return d
				}
			}
		}

	case "find":
		var roots []string
		hasDelete := false
		for i := 0; i < len(args); i++ {
			v := args[i].value
			if !strings.HasPrefix(v, "-") && len(roots) == 0 && v != "(" && v != "!" {
				roots = append(roots, v)
				continue
			}
			if len(roots) > 0 && !strings.HasPrefix(v, "-") && v != "(" && v != ")" && v != "!" && v != "," && len(roots) < 8 {
				// Stop collecting roots once we hit a find flag or operator
				if i > 0 && !strings.HasPrefix(args[i-1].value, "-") {
					roots = append(roots, v)
					continue
				}
			}
			if v == "-delete" {
				hasDelete = true
			}
			if v == "-exec" || v == "-execdir" {
				var subTokens []string
				j := i + 1
				for ; j < len(args); j++ {
					if args[j].value == ";" || args[j].value == "+" {
						break
					}
					subTokens = append(subTokens, args[j].value)
				}
				if len(subTokens) > 0 {
					subCmd := strings.Join(subTokens, " ")
					if d := evaluateShellCommand(subCmd, in, depth+1); !d.Allowed {
						return d
					}
					subBase := strings.ToLower(filepath.Base(subTokens[0]))
					if subBase == "rm" || subBase == "rmdir" || subBase == "unlink" || subBase == "mv" || subBase == "chmod" {
						if d := checkFindRoots(roots, in); !d.Allowed {
							return d
						}
					}
				}
				i = j
			}
		}
		if hasDelete {
			if d := checkFindRoots(roots, in); !d.Allowed {
				return d
			}
		}
	}

	if inlineScriptRunners[base] {
		for i := 0; i < len(args); i++ {
			v := args[i].value
			if v == "-c" || v == "-e" {
				if i+1 < len(args) {
					script := strings.ToLower(args[i+1].value)
					for _, term := range inlineScriptDangerTerms {
						if strings.Contains(script, term) {
							return safeApproveDecision{
								Allowed: false,
								Reason:  fmt.Sprintf("内联脚本包含敏感系统关键词 (%s)，需人工确认", term),
							}
						}
					}
					if in.DataDir != "" && strings.Contains(script, strings.ToLower(filepath.Clean(in.DataDir))) {
						return safeApproveDecision{Allowed: false, Reason: "内联脚本涉及应用数据配置目录，需人工确认"}
					}
				}
				i++
			}
		}
	}

	return safeApproveDecision{Allowed: true}
}

func checkFindRoots(roots []string, in safeApproveInput) safeApproveDecision {
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, r := range roots {
		if r == "/" || r == "/*" || r == "~" || r == "~/" {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准在系统根目录上执行 find 删除或批量修改"}
		}
		if d := checkWritePath(r, in, true); !d.Allowed {
			// Allow find . -delete when '.' is strictly used to target children of workspace, not root itself.
			if r == "." && in.Workspace != "" && !isHardSystemWritePath(filepath.Clean(in.Workspace), in) {
				continue
			}
			return d
		}
	}
	return safeApproveDecision{Allowed: true}
}

func isDangerousChmodMode(mode string) bool {
	m := strings.TrimSpace(mode)
	if m == "" {
		return false
	}
	allOctal := true
	for _, r := range m {
		if r < '0' || r > '7' {
			allOctal = false
			break
		}
	}
	if allOctal && len(m) == 4 {
		switch m[0] {
		case '2', '3', '4', '5', '6', '7':
			return true
		}
		return false
	}
	if (strings.Contains(m, "+") || strings.Contains(m, "=")) && strings.Contains(m, "s") {
		return true
	}
	return false
}

func checkDeleteTarget(raw string, in safeApproveInput) safeApproveDecision {
	t := strings.TrimSpace(raw)
	if t == "" {
		return safeApproveDecision{Allowed: false, Reason: "删除目标为空，需人工确认"}
	}
	switch t {
	case "/", "/*", "~", "~/", ".", "..", "./", "../":
		return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("禁止自动批准删除关键目录 %s", t)}
	}
	if strings.HasPrefix(t, "~") {
		return safeApproveDecision{Allowed: false, Reason: "禁止自动批准删除家目录通配路径"}
	}

	hasGlob := strings.ContainsAny(t, "*?[]")
	candidate := t
	if hasGlob {
		candidate = stripGlobBase(t)
	}
	clean, isAbs := normalizeAbsPath(candidate, in.Workspace)
	if !isAbs {
		return safeApproveDecision{Allowed: false, Reason: "无法解析待删除路径，需人工确认"}
	}
	if clean == "/" || volMountRe.MatchString(clean) || clean == "/tmp" {
		return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("禁止自动批准删除系统/挂载根路径 %s", clean)}
	}
	if isAppConfigPath(clean, in.DataDir) || isHardSystemWritePath(clean, in) {
		return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("删除目标位于受保护的系统路径 (%s)，需人工确认", clean)}
	}
	if !hasGlob {
		if in.Workspace != "" && sameResolvedPath(clean, in.Workspace) {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准删除整个工作区根目录"}
		}
		if in.ScopedRoot != "" && sameResolvedPath(clean, in.ScopedRoot) {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准删除专属工作区根目录"}
		}
	}

	allowedRoots := allowedWriteRoots(in)
	if len(allowedRoots) == 0 || !isWithinAny(clean, allowedRoots) {
		return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("删除目标超出允许的工作目录 (%s)，需人工确认", clean)}
	}
	if in.ScopedRoot != "" && !isWithinAny(clean, scopedAllowedRoots(in)) {
		return safeApproveDecision{Allowed: false, Reason: "删除目标超出专属工作文件夹范围，需人工确认"}
	}
	return safeApproveDecision{Allowed: true}
}

func checkReadPath(raw string, in safeApproveInput) safeApproveDecision {
	t := strings.TrimSpace(raw)
	if t == "" {
		return safeApproveDecision{Allowed: true}
	}
	if strings.HasPrefix(t, "~") {
		if in.ScopedRoot != "" {
			return safeApproveDecision{Allowed: false, Reason: "路径超出专属工作文件夹范围，需人工确认"}
		}
		return safeApproveDecision{Allowed: true}
	}
	clean, isAbs := normalizeAbsPath(t, in.Workspace)
	if !isAbs {
		return safeApproveDecision{Allowed: true}
	}
	if devBlockRe.MatchString(clean) {
		return safeApproveDecision{Allowed: false, Reason: "禁止自动批准访问底层块设备或内存设备"}
	}
	if strings.Contains(clean, "/.ssh/") || strings.HasSuffix(clean, "/.ssh") {
		return safeApproveDecision{Allowed: false, Reason: "禁止自动批准访问 SSH 凭据目录"}
	}
	for _, p := range sensitiveReadPrefixes {
		if clean == p || strings.HasPrefix(clean, p+"/") {
			return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("读取路径涉及系统敏感文件 (%s)，需人工确认", clean)}
		}
	}
	if isAppConfigPath(clean, in.DataDir) {
		return safeApproveDecision{Allowed: false, Reason: "禁止自动批准读取应用核心配置文件"}
	}
	if in.ScopedRoot != "" && !isSafeScopedReadAbs(clean) && !isWithinAny(clean, scopedAllowedRoots(in)) {
		return safeApproveDecision{Allowed: false, Reason: "读取路径超出专属工作文件夹范围，需人工确认"}
	}
	return safeApproveDecision{Allowed: true}
}

func checkWritePath(raw string, in safeApproveInput, blockRootSelf bool) safeApproveDecision {
	t := strings.TrimSpace(raw)
	if t == "" {
		return safeApproveDecision{Allowed: true}
	}
	if strings.HasPrefix(t, "~") {
		return safeApproveDecision{Allowed: false, Reason: "写入路径包含家目录引用，需人工确认"}
	}
	clean, isAbs := normalizeAbsPath(t, in.Workspace)
	if !isAbs {
		return safeApproveDecision{Allowed: false, Reason: "无法解析目标路径，需人工确认"}
	}
	if clean == "/" || volMountRe.MatchString(clean) {
		if blockRootSelf || clean == "/" {
			return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("禁止自动批准修改系统/挂载根路径 %s", clean)}
		}
	}
	if isAppConfigPath(clean, in.DataDir) {
		return safeApproveDecision{Allowed: false, Reason: "禁止自动批准修改应用核心配置或状态文件"}
	}
	if isHardSystemWritePath(clean, in) {
		return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("目标路径位于受保护的系统目录 (%s)，需人工确认", clean)}
	}
	if blockRootSelf {
		if clean == "/tmp" {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准删除或移动 /tmp 根目录"}
		}
		if in.Workspace != "" && sameResolvedPath(clean, in.Workspace) {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准删除或移动工作区根目录"}
		}
		if in.ScopedRoot != "" && sameResolvedPath(clean, in.ScopedRoot) {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准删除或移动专属工作区根目录"}
		}
	}
	allowedRoots := allowedWriteRoots(in)
	if len(allowedRoots) > 0 && !isWithinAny(clean, allowedRoots) {
		return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("目标路径超出允许的工作目录 (%s)，需人工确认", clean)}
	}
	if in.ScopedRoot != "" && !isWithinAny(clean, scopedAllowedRoots(in)) {
		return safeApproveDecision{Allowed: false, Reason: "目标路径超出专属工作文件夹范围，需人工确认"}
	}
	return safeApproveDecision{Allowed: true}
}

func checkGeneralArgPath(raw string, in safeApproveInput) safeApproveDecision {
	t := strings.TrimSpace(raw)
	if t == "" || t == "-" {
		return safeApproveDecision{Allowed: true}
	}
	// Strip flag prefix like --file=/etc/hosts
	if strings.HasPrefix(t, "--") {
		if idx := strings.IndexByte(t, '='); idx > 0 {
			t = strings.TrimSpace(t[idx+1:])
		} else {
			return safeApproveDecision{Allowed: true}
		}
	} else if strings.HasPrefix(t, "-") {
		if extracted, ok := extractShortFlagAbsPath(t); ok {
			t = extracted
		} else {
			return safeApproveDecision{Allowed: true}
		}
	}
	if strings.Contains(t, "://") {
		return safeApproveDecision{Allowed: true}
	}

	if strings.HasPrefix(t, "/") {
		clean := filepath.Clean(t)
		if isSafeRedirectTarget(clean) || isSafeScopedBinOrDev(clean) {
			return safeApproveDecision{Allowed: true}
		}
		if devBlockRe.MatchString(clean) {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准访问底层块设备或内存设备"}
		}
		if isAppConfigPath(clean, in.DataDir) {
			return safeApproveDecision{Allowed: false, Reason: "禁止自动批准访问应用核心配置或状态文件"}
		}
		if isHardSystemConfigArg(clean, in) {
			return safeApproveDecision{Allowed: false, Reason: fmt.Sprintf("参数涉及系统关键路径 (%s)，需人工确认", clean)}
		}
		if in.ScopedRoot != "" && !isSafeScopedReadAbs(clean) && !isWithinAny(clean, scopedAllowedRoots(in)) {
			return safeApproveDecision{Allowed: false, Reason: "参数路径超出专属工作文件夹范围，需人工确认"}
		}
		return safeApproveDecision{Allowed: true}
	}

	if in.ScopedRoot != "" && strings.Contains(t, "..") {
		if clean, ok := normalizeAbsPath(t, in.Workspace); ok {
			if !isWithinAny(clean, scopedAllowedRoots(in)) {
				return safeApproveDecision{Allowed: false, Reason: "相对路径穿越专属工作文件夹范围，需人工确认"}
			}
		}
	}
	return safeApproveDecision{Allowed: true}
}

func extractDownloadShortFlagTarget(base, v string) (val string, consumesNext bool, matched bool) {
	if !strings.HasPrefix(v, "-") || strings.HasPrefix(v, "--") || len(v) < 2 {
		return "", false, false
	}
	flags := v[1:]
	for idx := 0; idx < len(flags); idx++ {
		ch := flags[idx]
		if base == "curl" && ch == 'o' {
			if idx+1 < len(flags) {
				return flags[idx+1:], false, true
			}
			return "", true, true
		}
		if base == "wget" && (ch == 'O' || ch == 'P') {
			if idx+1 < len(flags) {
				return flags[idx+1:], false, true
			}
			return "", true, true
		}
		// Only skip known boolean short flags so value-bearing flags like -dfoo or -uuser:pass
		// do not falsely match an embedded 'o'/'O'/'P' character.
		if base == "curl" {
			switch ch {
			case 's', 'S', 'L', 'k', 'i', 'I', 'v', 'f', 'G', 'J', 'O', 'Z', 'q', 'g', '4', '6', '0', 'N':
				continue
			default:
				return "", false, false
			}
		}
		if base == "wget" {
			switch ch {
			case 'q', 'v', 'n', 'r', 'c', 'N', 'p', 'k', 'K', 'E', 'H', 'm', 'x', 'b', '4', '6', 'S', 'd':
				continue
			default:
				return "", false, false
			}
		}
	}
	return "", false, false
}

func extractShortFlagAbsPath(t string) (string, bool) {
	if !strings.HasPrefix(t, "-") || strings.HasPrefix(t, "--") || len(t) <= 3 {
		return "", false
	}
	idx := strings.IndexByte(t[2:], '/')
	if idx < 0 {
		return "", false
	}
	slashIdx := 2 + idx
	pathPart := t[slashIdx:]
	if len(pathPart) <= 1 {
		return "", false
	}
	prefix := t[1:slashIdx]
	if strings.HasSuffix(prefix, "=") {
		prefix = prefix[:len(prefix)-1]
	}
	if len(prefix) == 0 {
		return "", false
	}
	for i := 0; i < len(prefix); i++ {
		c := prefix[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return "", false
		}
	}
	return pathPart, true
}

func isHardSystemConfigArg(clean string, in safeApproveInput) bool {
	if clean == "/etc" || strings.HasPrefix(clean, "/etc/") ||
		clean == "/boot" || strings.HasPrefix(clean, "/boot/") ||
		clean == "/proc/sys" || strings.HasPrefix(clean, "/proc/sys/") ||
		clean == "/sys" || strings.HasPrefix(clean, "/sys/") ||
		clean == "/usr/trim" || strings.HasPrefix(clean, "/usr/trim/") ||
		clean == "/var/apps" || strings.HasPrefix(clean, "/var/apps/") ||
		clean == "/root" || strings.HasPrefix(clean, "/root/") ||
		volSysDirRe.MatchString(clean) {
		return true
	}
	if volAppDataDirRe.MatchString(clean) {
		if in.Workspace != "" && fsapi.IsWithinRoot(in.Workspace, clean) && !isAppConfigPath(clean, in.DataDir) {
			return false
		}
		if len(in.ExtraDirs) > 0 && isWithinAny(clean, in.ExtraDirs) && !isAppConfigPath(clean, in.DataDir) {
			return false
		}
		return true
	}
	return false
}

func isHardSystemWritePath(clean string, in safeApproveInput) bool {
	if devBlockRe.MatchString(clean) {
		return true
	}
	for _, p := range hardSystemWritePrefixes {
		if clean == p || strings.HasPrefix(clean, p+"/") {
			return true
		}
	}
	if volSysDirRe.MatchString(clean) {
		return true
	}
	if volAppDataDirRe.MatchString(clean) {
		if in.Workspace != "" && fsapi.IsWithinRoot(in.Workspace, clean) && !isAppConfigPath(clean, in.DataDir) {
			return false
		}
		if len(in.ExtraDirs) > 0 && isWithinAny(clean, in.ExtraDirs) && !isAppConfigPath(clean, in.DataDir) {
			return false
		}
		return true
	}
	return false
}

func isAppConfigPath(clean, dataDir string) bool {
	if strings.TrimSpace(dataDir) == "" {
		return false
	}
	cleanData := filepath.Clean(strings.TrimSpace(dataDir))
	if !fsapi.IsWithinRoot(cleanData, clean) {
		return false
	}
	base := filepath.Base(clean)
	if filepath.Clean(filepath.Dir(clean)) == cleanData {
		if appConfigNames[base] {
			return true
		}
		for cfgName := range appConfigNames {
			if strings.HasPrefix(base, cfgName+".") {
				return true
			}
		}
	}
	return false
}

func isSafeRedirectTarget(raw string) bool {
	switch filepath.Clean(strings.TrimSpace(raw)) {
	case "/dev/null", "/dev/stdout", "/dev/stderr":
		return true
	default:
		return false
	}
}

func isSafeScopedBinOrDev(clean string) bool {
	switch clean {
	case "/dev/null", "/dev/zero", "/dev/urandom", "/dev/random",
		"/dev/stdin", "/dev/stdout", "/dev/stderr":
		return true
	}
	return false
}

func isSafeScopedReadAbs(clean string) bool {
	if isSafeScopedBinOrDev(clean) {
		return true
	}
	for _, p := range []string{"/tmp", "/usr/bin", "/bin", "/usr/local/bin"} {
		if clean == p || strings.HasPrefix(clean, p+"/") {
			return true
		}
	}
	return false
}

func allowedWriteRoots(in safeApproveInput) []string {
	var roots []string
	if strings.TrimSpace(in.Workspace) != "" {
		roots = append(roots, in.Workspace)
	}
	for _, d := range in.ExtraDirs {
		if strings.TrimSpace(d) != "" {
			roots = append(roots, d)
		}
	}
	roots = append(roots, "/tmp")
	return roots
}

func scopedAllowedRoots(in safeApproveInput) []string {
	var roots []string
	if strings.TrimSpace(in.ScopedRoot) != "" {
		roots = append(roots, in.ScopedRoot)
	}
	for _, d := range in.ExtraDirs {
		if strings.TrimSpace(d) != "" {
			roots = append(roots, d)
		}
	}
	return roots
}

func isWithinAny(target string, roots []string) bool {
	for _, r := range roots {
		if strings.TrimSpace(r) != "" && fsapi.IsWithinRoot(r, target) {
			return true
		}
	}
	return false
}

func sameResolvedPath(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	if ca == cb {
		return true
	}
	ra, errA := filepath.EvalSymlinks(ca)
	rb, errB := filepath.EvalSymlinks(cb)
	if errA == nil && errB == nil {
		return filepath.Clean(ra) == filepath.Clean(rb)
	}
	return false
}

func normalizeAbsPath(raw, workspace string) (string, bool) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", false
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), true
	}
	if strings.TrimSpace(workspace) != "" {
		return filepath.Clean(filepath.Join(strings.TrimSpace(workspace), p)), true
	}
	return filepath.Clean(p), false
}

func stripGlobBase(p string) string {
	idx := strings.IndexAny(p, "*?[")
	if idx < 0 {
		return p
	}
	prefix := p[:idx]
	if prefix == "" {
		return "."
	}
	slashIdx := strings.LastIndexByte(prefix, '/')
	if slashIdx < 0 {
		return "."
	}
	if slashIdx == 0 {
		return "/"
	}
	return prefix[:slashIdx]
}

func splitShellCommand(cmd string) ([]shellSegment, []string) {
	var segments []shellSegment
	var subshells []string
	var cur strings.Builder

	inSingle := false
	inDouble := false
	nextPiped := false

	flush := func(pipedAfter bool) {
		s := strings.TrimSpace(cur.String())
		if s != "" {
			segments = append(segments, shellSegment{text: s, pipedFromPrev: nextPiped})
		}
		cur.Reset()
		nextPiped = pipedAfter
	}

	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if inSingle {
			cur.WriteByte(ch)
			if ch == '\'' {
				inSingle = false
			}
			continue
		}

		if ch == '\\' && i+1 < len(cmd) {
			cur.WriteByte(ch)
			cur.WriteByte(cmd[i+1])
			i++
			continue
		}

		// Extract $(...) outside single quotes
		if ch == '$' && i+1 < len(cmd) && cmd[i+1] == '(' {
			end := findMatchingParen(cmd, i+1)
			if end > i+1 {
				subshells = append(subshells, cmd[i+2:end])
				cur.WriteString(cmd[i : end+1])
				i = end
				continue
			}
		}

		// Extract backticks outside single quotes
		if ch == '`' {
			end := findMatchingBacktick(cmd, i)
			if end > i {
				subshells = append(subshells, cmd[i+1:end])
				cur.WriteString(cmd[i : end+1])
				i = end
				continue
			}
		}

		if inDouble {
			cur.WriteByte(ch)
			if ch == '"' {
				inDouble = false
			}
			continue
		}

		if ch == '\'' {
			inSingle = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' {
			inDouble = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '#' && (cur.Len() == 0 || cmd[i-1] == ' ' || cmd[i-1] == '\t' || cmd[i-1] == '\n' || cmd[i-1] == ';') {
			for i < len(cmd) && cmd[i] != '\n' {
				i++
			}
			flush(false)
			continue
		}

		if ch == ';' || ch == '\n' {
			flush(false)
			continue
		}
		if ch == '&' {
			if i+1 < len(cmd) && cmd[i+1] == '&' {
				flush(false)
				i++
				continue
			}
			// Keep >& and &> together as redirection operators
			if (cur.Len() > 0 && cur.String()[cur.Len()-1] == '>') || (i+1 < len(cmd) && cmd[i+1] == '>') {
				cur.WriteByte(ch)
				continue
			}
			flush(false)
			continue
		}
		if ch == '|' {
			if i+1 < len(cmd) && cmd[i+1] == '|' {
				flush(false)
				i++
				continue
			}
			// Keep >| together as clobber redirection
			if cur.Len() > 0 && cur.String()[cur.Len()-1] == '>' {
				cur.WriteByte(ch)
				continue
			}
			flush(true)
			continue
		}

		cur.WriteByte(ch)
	}
	flush(false)
	return segments, subshells
}

func findMatchingParen(s string, openIdx int) int {
	depth := 0
	inSingle := false
	inDouble := false
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if ch == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func findMatchingBacktick(s string, openIdx int) int {
	for i := openIdx + 1; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == '`' {
			return i
		}
	}
	return -1
}

func tokenizeShellSegment(seg string) ([]shellToken, []string) {
	var rawTokens []shellToken
	var cur strings.Builder
	hasToken := false
	hasVar := false
	inSingle := false
	inDouble := false

	flush := func() {
		if hasToken || cur.Len() > 0 {
			rawTokens = append(rawTokens, shellToken{
				value:           cur.String(),
				hasUnescapedVar: hasVar,
			})
		}
		cur.Reset()
		hasToken = false
		hasVar = false
	}

	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if ch == '\\' && i+1 < len(seg) {
			hasToken = true
			cur.WriteByte(seg[i+1])
			i++
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
			} else {
				if ch == '$' || ch == '`' {
					hasVar = true
				}
				cur.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
			hasToken = true
		case '"':
			inDouble = true
			hasToken = true
		case ' ', '\t', '\r', '\n':
			flush()
		default:
			if ch == '$' || ch == '`' {
				hasVar = true
			}
			hasToken = true
			cur.WriteByte(ch)
		}
	}
	flush()

	var tokens []shellToken
	var redirects []string
	for i := 0; i < len(rawTokens); i++ {
		v := rawTokens[i].value
		if m := redirectPrefixRe.FindStringSubmatch(v); m != nil {
			target := strings.TrimSpace(m[1])
			if target == "" && i+1 < len(rawTokens) {
				target = strings.TrimSpace(rawTokens[i+1].value)
				i++
			}
			if target != "" && !strings.HasPrefix(target, "&") {
				redirects = append(redirects, target)
			}
			continue
		}
		tokens = append(tokens, rawTokens[i])
	}
	return tokens, redirects
}

func unwrapShellCommand(tokens []shellToken) ([]shellToken, bool) {
	viaXargs := false
	idx := 0
	for idx < len(tokens) {
		for idx < len(tokens) && envAssignRe.MatchString(tokens[idx].value) {
			idx++
		}
		if idx >= len(tokens) {
			return nil, viaXargs
		}
		base := strings.ToLower(filepath.Base(tokens[idx].value))
		switch base {
		case "env":
			idx++
			for idx < len(tokens) {
				v := tokens[idx].value
				if v == "--" {
					idx++
					break
				}
				if v == "-u" || v == "--unset" || v == "-C" || v == "--chdir" {
					idx += 2
					continue
				}
				if strings.HasPrefix(v, "-") {
					idx++
					continue
				}
				break
			}
		case "nohup", "command", "builtin", "exec", "time":
			idx++
			for idx < len(tokens) && strings.HasPrefix(tokens[idx].value, "-") {
				if tokens[idx].value == "--" {
					idx++
					break
				}
				idx++
			}
		case "nice":
			idx++
			for idx < len(tokens) && strings.HasPrefix(tokens[idx].value, "-") {
				v := tokens[idx].value
				if v == "--" {
					idx++
					break
				}
				if v == "-n" || v == "--adjustment" {
					idx += 2
					continue
				}
				idx++
			}
		case "ionice":
			idx++
			for idx < len(tokens) && strings.HasPrefix(tokens[idx].value, "-") {
				v := tokens[idx].value
				if v == "--" {
					idx++
					break
				}
				if v == "-c" || v == "-n" || v == "-p" || v == "-P" || v == "-u" {
					idx += 2
					continue
				}
				idx++
			}
		case "stdbuf":
			idx++
			for idx < len(tokens) && strings.HasPrefix(tokens[idx].value, "-") {
				v := tokens[idx].value
				if v == "--" {
					idx++
					break
				}
				if v == "-i" || v == "-o" || v == "-e" {
					idx += 2
					continue
				}
				idx++
			}
		case "timeout":
			idx++
			for idx < len(tokens) && strings.HasPrefix(tokens[idx].value, "-") {
				v := tokens[idx].value
				if v == "--" {
					idx++
					break
				}
				if v == "-k" || v == "-s" || v == "--kill-after" || v == "--signal" {
					idx += 2
					continue
				}
				idx++
			}
			// Skip the duration argument
			if idx < len(tokens) {
				idx++
			}
		case "xargs":
			viaXargs = true
			idx++
			for idx < len(tokens) && strings.HasPrefix(tokens[idx].value, "-") {
				v := tokens[idx].value
				if v == "--" {
					idx++
					break
				}
				if v == "-I" || v == "-n" || v == "-P" || v == "-d" || v == "-L" || v == "-E" || v == "-a" || v == "-s" {
					idx += 2
					continue
				}
				idx++
			}
		default:
			return tokens[idx:], viaXargs
		}
	}
	return nil, viaXargs
}

func findShellDashCArg(args []shellToken) (string, bool) {
	for i := 0; i < len(args); i++ {
		v := args[i].value
		if v == "--" {
			return "", false
		}
		if !strings.HasPrefix(v, "-") {
			return "", false
		}
		if v == "-c" || (!strings.HasPrefix(v, "--") && strings.Contains(v[1:], "c")) {
			if i+1 < len(args) {
				return args[i+1].value, true
			}
			return "", false
		}
	}
	return "", false
}

func pickAllowOnceOption(opts []PermissionOption) string {
	for _, o := range opts {
		if o.Kind == "allow_once" {
			return o.OptionID
		}
	}
	for _, o := range opts {
		lowerKind := strings.ToLower(o.Kind)
		if strings.HasPrefix(lowerKind, "reject") || lowerKind == "allow_always" {
			continue
		}
		lowerID := strings.ToLower(o.OptionID)
		if strings.Contains(lowerID, "allow") || strings.Contains(lowerID, "once") || strings.Contains(lowerID, "proceed") {
			return o.OptionID
		}
	}
	return pickAllowOption(opts)
}
