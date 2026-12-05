package platform

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ProcessCommand reports a process's executable path and arguments.
func ProcessCommand(pid int) (string, []string, error) {
	return processCommandFrom("/proc/"+strconv.Itoa(pid), os.Stat)
}

func processCommandFrom(base string, stat func(string) (os.FileInfo, error)) (string, []string, error) {
	exeLink := base + "/exe"
	executable, err := os.Readlink(exeLink)
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(base + "/cmdline")
	if err != nil {
		return "", nil, err
	}
	// Linux appends " (deleted)" to /proc/<pid>/exe when the file is replaced under a
	// running process. Compare the live /proc/<pid>/exe inode with the literal suffixed
	// path: same dev+inode means a real file literally named "... (deleted)"; ENOENT or
	// a different dev+inode means an unlinked executable (strip once); any other lookup
	// error leaves the executable unproven (#845).
	if strings.HasSuffix(executable, " (deleted)") {
		liveInfo, err := stat(exeLink)
		if err != nil {
			return "", nil, err
		}
		pathInfo, err := stat(executable)
		switch {
		case err == nil:
			if !os.SameFile(liveInfo, pathInfo) {
				executable = strings.TrimSuffix(executable, " (deleted)")
			}
		case errors.Is(err, os.ErrNotExist):
			executable = strings.TrimSuffix(executable, " (deleted)")
		default:
			return "", nil, err
		}
	}
	return executable, strings.Split(strings.TrimRight(string(data), "\x00"), "\x00"), nil
}

// ProcessParents reports the parent of every process this user can see. A process that
// exits during the scan is left out.
func ProcessParents() (map[int]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	parents := map[int]int{}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		data, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			continue
		}
		// The command name is in parentheses and can hold any character; the state and the
		// parent follow the last closing parenthesis.
		end := strings.LastIndexByte(string(data), ')')
		if end < 0 {
			continue
		}
		fields := strings.Fields(string(data[end+1:]))
		if len(fields) < 2 {
			continue
		}
		if parent, err := strconv.Atoi(fields[1]); err == nil {
			parents[pid] = parent
		}
	}
	if len(parents) == 0 {
		return nil, errors.New("process table unreadable")
	}
	return parents, nil
}

// ProcessParent reports the parent of one process: field 4 of /proc/<pid>/stat. An ancestry
// walk reads only its own steps, not the whole table (#758). ErrProcessGone means no such
// process.
func ProcessParent(pid int) (int, error) {
	if pid <= 0 {
		return 0, ErrProcessGone
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, os.ErrNotExist) {
		return 0, ErrProcessGone
	}
	if err != nil {
		return 0, err
	}
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return 0, errors.New("process stat unreadable")
	}
	fields := strings.Fields(string(data[end+1:]))
	if len(fields) < 2 {
		return 0, errors.New("process stat unreadable")
	}
	return strconv.Atoi(fields[1])
}

// ProcessStart reports a process's start time as an opaque value that identifies the process
// together with its ID: field 22 of /proc/<pid>/stat, in clock ticks since boot. Values are
// comparable only with other values of this host; ErrProcessGone means no such process.
func ProcessStart(pid int) (int64, error) {
	if pid <= 0 {
		return 0, ErrProcessGone
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, os.ErrNotExist) {
		return 0, ErrProcessGone
	}
	if err != nil {
		return 0, err
	}
	// Fields after the command name's closing parenthesis start with field 3 (the state).
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return 0, errors.New("process stat unreadable")
	}
	fields := strings.Fields(string(data[end+1:]))
	if len(fields) < 20 {
		return 0, errors.New("process stat unreadable")
	}
	return strconv.ParseInt(fields[19], 10, 64)
}

// ProcessEnvironment reports one variable of a process this user owns, from its initial
// environment. A missing variable is "" with no error.
func ProcessEnvironment(pid int, name string) (string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return "", err
	}
	for _, entry := range strings.Split(string(data), "\x00") {
		if value, ok := strings.CutPrefix(entry, name+"="); ok {
			return value, nil
		}
	}
	return "", nil
}

// ProcessGroups reports the parent, process group, controlling terminal and that terminal's
// foreground process group of every process this user can see: fields 4, 5, 7 and 8 of
// /proc/<pid>/stat, one read of each file. A process without a terminal has Terminal 0. A
// process that exits during the scan is left out.
func ProcessGroups() (map[int]ProcessGroup, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	groups := map[int]ProcessGroup{}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		data, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			continue
		}
		end := strings.LastIndexByte(string(data), ')')
		if end < 0 {
			continue
		}
		// Fields after the command name start with field 3 (the state).
		fields := strings.Fields(string(data[end+1:]))
		if len(fields) < 6 {
			continue
		}
		parent, parentErr := strconv.Atoi(fields[1])
		group, groupErr := strconv.Atoi(fields[2])
		terminal, terminalErr := strconv.Atoi(fields[4])
		foreground, foregroundErr := strconv.Atoi(fields[5])
		if parentErr == nil && groupErr == nil && terminalErr == nil && foregroundErr == nil {
			groups[pid] = ProcessGroup{Group: group, Terminal: terminal, Foreground: foreground, Parent: parent}
		}
	}
	if len(groups) == 0 {
		return nil, errors.New("process table unreadable")
	}
	return groups, nil
}

// userHZ is the clock tick of /proc/<pid>/stat start times: USER_HZ, 100 on every Linux
// architecture that Koinon builds for.
const userHZ = 100

// ProcessStartTime reports when a process started, on the wall clock: its start in clock
// ticks since boot (/proc/<pid>/stat) against the time since boot (/proc/uptime), which both
// count suspended time. The precision is one tick.
func ProcessStartTime(pid int) (time.Time, error) {
	ticks, err := ProcessStart(pid)
	if err != nil {
		return time.Time{}, err
	}
	now := time.Now()
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return time.Time{}, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return time.Time{}, errors.New("uptime unreadable")
	}
	uptime, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return time.Time{}, errors.New("uptime unreadable")
	}
	since := time.Duration(uptime*float64(time.Second)) - time.Duration(ticks)*time.Second/userHZ
	return now.Add(-since), nil
}

// DirectoryInUse reports whether any visible process has dir (or a path under it) as its
// working directory, executable, mapped file, or open file descriptor.
func DirectoryInUse(ctx context.Context, dir string) (bool, error) {
	target, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false, err
	}
	target = filepath.Clean(target)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		base := "/proc/" + entry.Name()
		if cwd, err := os.Readlink(base + "/cwd"); err == nil && pathWithinDir(cwd, target) {
			return true, nil
		}
		if exe, err := os.Readlink(base + "/exe"); err == nil && pathWithinDir(exe, target) {
			return true, nil
		}
		if processMapsHit(base+"/maps", target) {
			return true, nil
		}
		fds, err := os.ReadDir(base + "/fd")
		if err != nil {
			continue
		}
		for _, fd := range fds {
			if link, err := os.Readlink(base + "/fd/" + fd.Name()); err == nil && pathWithinDir(link, target) {
				return true, nil
			}
		}
	}
	return false, nil
}

// procMapPath returns the file mapped by one /proc/PID/maps line.
// The first five fields are the address, permissions, offset, device, and inode.
// Inode 0 is not a file. The pathname is the rest of the line, so spaces in it stay.
// A newline in the pathname stays as the four characters \012, so a checkout
// directory whose name contains a newline does not match.
func procMapPath(line string) (string, bool) {
	rest := line
	var inode string
	for i := 0; i < 5; i++ {
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			return "", false
		}
		end := strings.IndexAny(rest, " \t")
		if end < 0 {
			return "", false
		}
		if i == 4 {
			inode = rest[:end]
		}
		rest = rest[end:]
	}
	if inode == "0" {
		return "", false
	}
	// The bytes after the inode start with the field separator. Only that
	// separator is padding: a trailing space belongs to the pathname.
	path := strings.TrimLeft(rest, " \t")
	if path == "" {
		return "", false
	}
	return path, true
}

func processMapsHit(mapsPath, target string) bool {
	f, err := os.Open(mapsPath)
	if err != nil {
		return false
	}
	defer f.Close()
	// Split on LF only. bufio.ScanLines also drops a trailing CR, and that
	// byte can be part of the pathname.
	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			line = strings.TrimSuffix(line, "\n")
			if path, ok := procMapPath(line); ok && pathWithinDir(path, target) {
				return true
			}
		}
		if err != nil {
			return false
		}
	}
}

func pathWithinDir(candidate, root string) bool {
	if candidate == "" || !filepath.IsAbs(candidate) {
		return false
	}
	for _, path := range []string{candidate, strings.TrimSuffix(candidate, " (deleted)")} {
		clean := filepath.Clean(path)
		if clean == root {
			return true
		}
		if root == "/" {
			return strings.HasPrefix(clean, "/")
		}
		if strings.HasPrefix(clean, root+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}
