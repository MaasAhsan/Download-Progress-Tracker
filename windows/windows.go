//go:build windows

package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	appName  = "Download Tracker"
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	frameMs  = 33
	busyPoll = 250 * time.Millisecond
	idlePoll = 700 * time.Millisecond

	wmWake = 0x8000 + 1
	wmTray = 0x8000 + 2
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	registerClass     = user32.NewProc("RegisterClassExW")
	createWindow      = user32.NewProc("CreateWindowExW")
	defWindowProc     = user32.NewProc("DefWindowProcW")
	getMessage        = user32.NewProc("GetMessageW")
	translateMessage  = user32.NewProc("TranslateMessage")
	dispatchMessage   = user32.NewProc("DispatchMessageW")
	postMessage       = user32.NewProc("PostMessageW")
	postQuit          = user32.NewProc("PostQuitMessage")
	registerMessage   = user32.NewProc("RegisterWindowMessageW")
	showWindow        = user32.NewProc("ShowWindow")
	setWindowPos      = user32.NewProc("SetWindowPos")
	setTimer          = user32.NewProc("SetTimer")
	killTimer         = user32.NewProc("KillTimer")
	updateLayered     = user32.NewProc("UpdateLayeredWindow")
	systemParameters  = user32.NewProc("SystemParametersInfoW")
	getDpiForSystem   = user32.NewProc("GetDpiForSystem")
	getDC             = user32.NewProc("GetDC")
	releaseDC         = user32.NewProc("ReleaseDC")
	loadCursor        = user32.NewProc("LoadCursorW")
	setCursor         = user32.NewProc("SetCursor")
	loadIcon          = user32.NewProc("LoadIconW")
	trackMouse        = user32.NewProc("TrackMouseEvent")
	createPopupMenu   = user32.NewProc("CreatePopupMenu")
	destroyMenu       = user32.NewProc("DestroyMenu")
	appendMenu        = user32.NewProc("AppendMenuW")
	trackPopupMenu    = user32.NewProc("TrackPopupMenu")
	setForeground     = user32.NewProc("SetForegroundWindow")
	getCursorPos      = user32.NewProc("GetCursorPos")
	messageBox        = user32.NewProc("MessageBoxW")
	createCompatDC    = gdi32.NewProc("CreateCompatibleDC")
	createDIBSection  = gdi32.NewProc("CreateDIBSection")
	selectObject      = gdi32.NewProc("SelectObject")
	deleteObject      = gdi32.NewProc("DeleteObject")
	notifyIcon        = shell32.NewProc("Shell_NotifyIconW")
	browseForFolder   = shell32.NewProc("SHBrowseForFolderW")
	pathFromIDList    = shell32.NewProc("SHGetPathFromIDListW")
	notificationState = shell32.NewProc("SHQueryUserNotificationState")
	freeTaskMemory    = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")
	getModuleHandle   = kernel32.NewProc("GetModuleHandleW")
)

type (
	point     struct{ X, Y int32 }
	size      struct{ W, H int32 }
	rect      struct{ Left, Top, Right, Bottom int32 }
	blend     struct{ Op, Flags, Alpha, Format byte }
	windowMsg struct {
		Window  uintptr
		Message uint32
		W, L    uintptr
		Time    uint32
		At      point
		_       uint32
	}
	windowClass struct {
		Size, Style                        uint32
		Proc                               uintptr
		ClassExtra, WindowExtra            int32
		Instance, Icon, Cursor, Background uintptr
		Menu, Name                         *uint16
		SmallIcon                          uintptr
	}
	bitmapInfo struct {
		Size                   uint32
		Width, Height          int32
		Planes, Bits           uint16
		Compression, ImageSize uint32
		XPerMeter, YPerMeter   int32
		Used, Important        uint32
		_                      uint32
	}
	mouseTrack struct {
		Size, Flags uint32
		Window      uintptr
		Hover       uint32
	}
	trayIcon struct {
		Size        uint32
		Window      uintptr
		ID, Flags   uint32
		Message     uint32
		Icon        uintptr
		Tip         [128]uint16
		State, Mask uint32
		Info        [256]uint16
		Version     uint32
		Title       [64]uint16
		InfoFlags   uint32
		GUID        windows.GUID
		BalloonIcon uintptr
	}
	browseInfo struct {
		Owner, Root    uintptr
		Display, Title *uint16
		Flags          uint32
		Callback       uintptr
		Param          uintptr
		Image          int32
	}
)

func utf16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

// ---- settings

type Settings struct {
	Folders    []string `json:"folders"`     // watched besides Downloads
	ChosenOnly bool     `json:"chosen_only"` // leave every other folder alone
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "DownloadTracker", "settings.json")
}

func loadSettings() (s Settings) {
	if data, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(data, &s)
	}
	return s
}

func (s Settings) save() error {
	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.MkdirAll(filepath.Dir(settingsPath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(settingsPath(), data, 0o644)
}

// ---- folders

type entry struct {
	File
	dirSize int64
	dirTime time.Time
	hotTill time.Time
}

// Lister lists folders. Windows keeps a file's size in its folder out of date while the
// file is written, so files that are new or changing are asked directly.
type Lister struct{ known map[string]map[string]entry }

func (l *Lister) List(folder string, now time.Time) ([]File, error) {
	items, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	before := l.known[folder]
	current := make(map[string]entry, len(items))
	files := make([]File, 0, len(items))
	for _, item := range items {
		if !item.Type().IsRegular() || ignored(item.Name()) {
			continue
		}
		info, err := item.Info()
		if err != nil {
			continue
		}
		name := item.Name()
		e, ok := before[name]
		_, partial := cleanName(name)
		if !ok || partial || now.Before(e.hotTill) || e.dirSize != info.Size() || !e.dirTime.Equal(info.ModTime()) {
			id, size, err := identify(filepath.Join(folder, name))
			if err != nil {
				if !ok {
					continue
				}
				id, size = e.ID, e.Size
			}
			if before != nil && (!ok || size != e.Size || id != e.ID) {
				e.hotTill = now.Add(time.Minute)
			}
			e.File = File{ID: id, Name: name, Size: size, Modified: info.ModTime()}
			e.dirSize, e.dirTime = info.Size(), info.ModTime()
		}
		current[name] = e
		files = append(files, e.File)
	}
	l.known[folder] = current
	return files, nil
}

// identify asks for a file's number and size. It asks for no access to what is in it
// and keeps no other program from reading, writing, renaming or deleting it.
func identify(path string) (string, int64, error) {
	f, err := identifyNew(path)
	return f.ID, f.Size, err
}

func identifyNew(path string) (File, error) {
	h, err := openQuietly(path)
	if err != nil {
		return File{}, err
	}
	defer windows.CloseHandle(h)
	var i windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &i); err != nil {
		return File{}, err
	}
	if i.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return File{}, errors.New("a folder")
	}
	return File{
		ID:       fmt.Sprintf("%x-%x-%x", i.VolumeSerialNumber, i.FileIndexHigh, i.FileIndexLow),
		Name:     filepath.Base(path),
		Size:     int64(i.FileSizeHigh)<<32 | int64(i.FileSizeLow),
		Modified: time.Unix(0, i.LastWriteTime.Nanoseconds()),
	}, nil
}

func openQuietly(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(name, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

// fromInternet says whether Windows' "came from the internet" mark is on a file. It only
// asks if the mark is there; the address inside it is not read.
func fromInternet(path string) bool {
	h, err := openQuietly(path + ":Zone.Identifier")
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// innerDrives are the drives inside the computer. Listening on a USB drive would keep
// it from being ejected.
func innerDrives() (out []string) {
	mask, _ := windows.GetLogicalDrives()
	for i := range 26 {
		root := string(rune('A'+i)) + `:\`
		if mask&(1<<i) != 0 && windows.GetDriveType(utf16(root)) == windows.DRIVE_FIXED && !onUSB(root[:2]) {
			out = append(out, root)
		}
	}
	return out
}

func onUSB(letter string) bool {
	h, err := windows.CreateFile(utf16(`\\.\`+letter), 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var query [12]byte // STORAGE_PROPERTY_QUERY for the device itself
	var got [1024]byte // STORAGE_DEVICE_DESCRIPTOR, with the bus type at 28
	var n uint32
	err = windows.DeviceIoControl(h, 0x2d1400, &query[0], uint32(len(query)), &got[0], uint32(len(got)), &n, nil)
	return err == nil && n >= 32 && binary.LittleEndian.Uint32(got[28:]) == 7
}

// listen passes on what Windows says is changing on a drive.
func listen(root string, out chan<- Change) {
	h, err := windows.CreateFile(utf16(root), windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	words := make([]uint32, 16<<10) // Windows wants it on a 4-byte boundary
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&words[0])), len(words)*4)
	const kinds = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	old := ""
	for {
		var n uint32
		err := windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, kinds, &n, nil, 0)
		if err == windows.ERROR_NOTIFY_ENUM_DIR {
			continue // too much at once, some of it is lost
		}
		if err != nil {
			return
		}
		for at := uint32(0); at+12 <= n; {
			next := binary.LittleEndian.Uint32(buf[at:])
			action := binary.LittleEndian.Uint32(buf[at+4:])
			size := binary.LittleEndian.Uint32(buf[at+8:])
			if at+12+size > n {
				break
			}
			name := make([]uint16, size/2)
			for i := range name {
				name[i] = binary.LittleEndian.Uint16(buf[at+12+uint32(i)*2:])
			}
			inside := windows.UTF16ToString(name)
			c := Change{Path: root + inside, Added: action == windows.FILE_ACTION_ADDED}
			switch action {
			case windows.FILE_ACTION_RENAMED_OLD_NAME:
				old = c.Path
			case windows.FILE_ACTION_RENAMED_NEW_NAME:
				c.Old, old = old, ""
			}
			if action != windows.FILE_ACTION_REMOVED && action != windows.FILE_ACTION_RENAMED_OLD_NAME && !offLimits(inside) {
				select {
				case out <- c:
				default:
				}
			}
			if next == 0 {
				break
			}
			at += next
		}
	}
}

// ---- the app

type App struct {
	window     uintptr
	popup      *Popup
	ink        *Ink
	fonts      []*sfnt.Font
	img        *image.RGBA
	memory     uintptr
	bitmap     uintptr
	bits       []byte
	visible    bool
	ticking    bool
	tracking   bool
	trayAgain  uint32
	fullscreen bool
	checked    time.Time

	lock     sync.Mutex
	list     []Download
	settings Settings
}

var app = &App{popup: NewPopup()}

func downloadsFolder() string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

func (a *App) folders() []string {
	a.lock.Lock()
	defer a.lock.Unlock()
	return append([]string{downloadsFolder()}, a.settings.Folders...)
}

func (a *App) everywhere() bool {
	a.lock.Lock()
	defer a.lock.Unlock()
	return !a.settings.ChosenOnly
}

func (a *App) watch() {
	lister, watcher := &Lister{known: map[string]map[string]entry{}}, NewWatcher()
	finder := NewFinder(identifyNew, fromInternet)
	changes := make(chan Change, 8192)
	for _, root := range innerDrives() {
		go listen(root, changes)
	}
	for {
		now := time.Now()
		folders, everywhere := a.folders(), a.everywhere()
		// Telegram saves into a folder of its own inside Downloads.
		folders = append(folders, filepath.Join(folders[0], "Telegram Desktop"))
		for _, folder := range folders {
			// A folder that can't be read just now (a drive unplugged) is not an empty one.
			if files, err := lister.List(folder, now); err == nil {
				watcher.Look(folder, files, now)
			}
		}
		for waiting := len(changes); waiting > 0; waiting-- {
			if c := <-changes; everywhere {
				finder.Note(c, now)
			}
		}
		if everywhere {
			finder.Look(watcher, folders, now)
		} else {
			finder = NewFinder(identifyNew, fromInternet)
		}
		list := make([]Download, 0, len(watcher.downloads))
		busy := false
		for _, d := range watcher.downloads {
			one := *d
			one.marks = nil
			list = append(list, one)
			busy = busy || !d.Over()
		}
		a.lock.Lock()
		a.list = list
		a.lock.Unlock()
		if len(list) > 0 {
			postMessage.Call(a.window, wmWake, 0, 0)
		}
		if busy {
			time.Sleep(busyPoll)
		} else {
			time.Sleep(idlePoll)
		}
	}
}

func systemFlag(action uintptr) bool {
	var on int32
	systemParameters.Call(action, 0, uintptr(unsafe.Pointer(&on)), 0)
	return on != 0
}

func workArea() rect {
	var r rect
	systemParameters.Call(0x30, 0, uintptr(unsafe.Pointer(&r)), 0) // SPI_GETWORKAREA
	return r
}

func currentScale() float64 {
	if getDpiForSystem.Find() != nil {
		return 1
	}
	dpi, _, _ := getDpiForSystem.Call()
	return max(1, float64(dpi)/96)
}

// Fonts for names in scripts that Inter has no letters for.
func fallbackFonts() (out []*sfnt.Font) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Fonts, 0)
	if err != nil {
		return nil
	}
	for _, name := range []string{"segoeui.ttf", "YuGothM.ttc", "msyh.ttc", "malgun.ttf", "seguisym.ttf"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if c, err := opentype.ParseCollection(data); err == nil {
			if f, err := c.Font(0); err == nil {
				out = append(out, f)
			}
		}
	}
	return out
}

func (a *App) prepare(scale float64) {
	if a.ink != nil && a.ink.scale == scale {
		return
	}
	a.ink = NewInk(scale, a.fonts)
	w, h := WindowSize(scale)
	a.img = image.NewRGBA(image.Rect(0, 0, w, h))
	if a.memory == 0 {
		a.memory, _, _ = createCompatDC.Call(0)
	}
	info := bitmapInfo{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	var bits unsafe.Pointer
	bitmap, _, _ := createDIBSection.Call(a.memory, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		fail("Windows would not give the popup a picture to draw on.")
	}
	selectObject.Call(a.memory, bitmap)
	if a.bitmap != 0 {
		deleteObject.Call(a.bitmap)
	}
	a.bitmap, a.bits = bitmap, unsafe.Slice((*byte)(bits), w*h*4)
}

func (a *App) place() (left, top int32) {
	s := a.ink.scale
	area := workArea()
	w, h := a.img.Rect.Dx(), a.img.Rect.Dy()
	gap := int32((margin - 14) * s)
	return area.Right - int32(w) + gap, area.Bottom - int32(h) + gap + int32(a.popup.Drop()*s)
}

// quiet says a game or a presentation has the screen.
func (a *App) quiet(now time.Time) bool {
	if now.Sub(a.checked) > time.Second {
		a.checked = now
		var state int32
		notificationState.Call(uintptr(unsafe.Pointer(&state)))
		a.fullscreen = state == 3 || state == 4
	}
	return a.fullscreen
}

func (a *App) frame() {
	now := time.Now()
	a.lock.Lock()
	list := slices.Clone(a.list)
	a.lock.Unlock()
	a.popup.Update(list, now)
	if !a.popup.Step(now) || a.quiet(now) {
		a.show(false)
		if len(a.popup.rows) == 0 {
			killTimer.Call(a.window, 1)
			a.ticking = false
			// The settings may have changed by the next time it opens.
			a.popup.Still = !systemFlag(0x1042) // SPI_GETCLIENTAREAANIMATION
			a.prepare(currentScale())
		}
		return
	}
	a.popup.Draw(a.img, a.ink)
	for i := 0; i < len(a.bits); i += 4 {
		p := a.img.Pix[i : i+4 : i+4]
		q := a.bits[i : i+4 : i+4]
		q[0], q[1], q[2], q[3] = p[2], p[1], p[0], p[3]
	}
	left, top := a.place()
	at, zero := point{left, top}, point{}
	dim := size{int32(a.img.Rect.Dx()), int32(a.img.Rect.Dy())}
	how := blend{Alpha: byte(a.popup.Alpha()*255 + 0.5), Format: 1}
	updateLayered.Call(a.window, 0, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&dim)),
		a.memory, uintptr(unsafe.Pointer(&zero)), 0, uintptr(unsafe.Pointer(&how)), 2)
	a.show(true)
}

func (a *App) show(yes bool) {
	if yes == a.visible {
		return
	}
	a.visible = yes
	if yes {
		// On top, without taking the keyboard.
		setWindowPos.Call(a.window, ^uintptr(0), 0, 0, 0, 0, 0x1|0x2|0x10|0x40)
	} else {
		showWindow.Call(a.window, 0)
	}
}

func (a *App) wake() {
	if !a.ticking {
		a.ticking = true
		setTimer.Call(a.window, 1, frameMs, 0)
		a.frame()
	}
}

func openFolder(path string) { exec.Command("explorer.exe", path).Start() }

func showFile(path string) {
	if _, err := os.Stat(path); err != nil {
		openFolder(filepath.Dir(path))
		return
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	cmd.Start()
}

// ---- tray

func (a *App) tray(action uintptr) {
	module, _, _ := getModuleHandle.Call(0)
	icon, _, _ := loadIcon.Call(module, 1)
	if icon == 0 {
		icon, _, _ = loadIcon.Call(0, 32512)
	}
	t := trayIcon{Window: a.window, ID: 1, Flags: 1 | 2 | 4, Message: wmTray, Icon: icon}
	t.Size = uint32(unsafe.Sizeof(t))
	copy(t.Tip[:], windows.StringToUTF16(appName))
	notifyIcon.Call(action, uintptr(unsafe.Pointer(&t)))
}

func startsWithWindows() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(appName)
	return err == nil
}

func setStartsWithWindows(on bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		return k.DeleteValue(appName)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(appName, `"`+exe+`"`)
}

func (a *App) menu() {
	const (
		text, grey, checked, separator = 0x0, 0x1, 0x8, 0x800
		open, reset, start, add, quit  = 1, 2, 3, 4, 5
		every, firstFolder             = 6, 100
	)
	m, _, _ := createPopupMenu.Call()
	defer destroyMenu.Call(m)
	item := func(flags, id uintptr, label string) {
		appendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(utf16(label))))
	}
	item(text, open, "Open Downloads")
	hidden := uintptr(text)
	if len(a.popup.hidden) == 0 {
		hidden = grey
	}
	item(hidden, reset, "Show hidden downloads")
	item(separator, 0, "")
	all := uintptr(text)
	if a.everywhere() {
		all = checked
	}
	item(all, every, "Find downloads in every folder")
	item(text, add, "Watch another folder…")
	extra := a.folders()[1:]
	for i, folder := range extra {
		item(text, uintptr(firstFolder+i), "Stop watching "+folder)
	}
	item(separator, 0, "")
	auto := uintptr(text)
	if startsWithWindows() {
		auto = checked
	}
	item(auto, start, "Start with Windows")
	item(text, quit, "Quit")

	var at point
	getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	setForeground.Call(a.window)
	picked, _, _ := trackPopupMenu.Call(m, 0x100|0x2, uintptr(at.X), uintptr(at.Y), 0, a.window, 0)
	switch {
	case picked == open:
		openFolder(downloadsFolder())
	case picked == reset:
		a.popup.Reset()
		a.wake()
	case picked == start:
		if err := setStartsWithWindows(auto == text); err != nil {
			warn("That could not be changed: " + err.Error())
		}
	case picked == every:
		a.change(func(s *Settings) { s.ChosenOnly = all == checked })
	case picked == add:
		if folder := a.pickFolder(); folder != "" && !slices.Contains(a.folders(), folder) {
			a.change(func(s *Settings) { s.Folders = append(s.Folders, folder) })
		}
	case picked == quit:
		a.quit()
	case picked >= firstFolder && int(picked-firstFolder) < len(extra):
		gone := extra[picked-firstFolder]
		a.change(func(s *Settings) {
			s.Folders = slices.DeleteFunc(s.Folders, func(f string) bool { return f == gone })
		})
	}
}

func (a *App) quit() {
	a.tray(2)
	postQuit.Call(0)
}

func (a *App) change(how func(*Settings)) {
	a.lock.Lock()
	how(&a.settings)
	err := a.settings.save()
	a.lock.Unlock()
	if err != nil {
		warn("The setting works until you quit, but could not be saved: " + err.Error())
	}
}

func (a *App) pickFolder() string {
	var name [260]uint16
	b := browseInfo{Display: &name[0], Title: utf16("Choose a folder to watch for downloads"), Flags: 0x1 | 0x40}
	id, _, _ := browseForFolder.Call(uintptr(unsafe.Pointer(&b)))
	if id == 0 {
		return ""
	}
	defer freeTaskMemory.Call(id)
	pathFromIDList.Call(id, uintptr(unsafe.Pointer(&name[0])))
	return windows.UTF16ToString(name[:])
}

func warn(text string) {
	messageBox.Call(0, uintptr(unsafe.Pointer(utf16(text))), uintptr(unsafe.Pointer(utf16(appName))), 0x30)
}

func fail(text string) { warn(text); os.Exit(1) }

// ---- the window

func (a *App) handle(window, message, w, l uintptr) uintptr {
	where := func() (float64, float64) {
		return float64(int16(l)) / a.ink.scale, float64(int16(l>>16)) / a.ink.scale
	}
	switch message {
	case 0x113: // WM_TIMER
		a.frame()
		return 0
	case wmWake:
		a.wake()
		return 0
	case wmTray:
		if l&0xffff == 0x202 || l&0xffff == 0x205 { // left or right button up
			a.menu()
		}
		return 0
	case 0x21: // WM_MOUSEACTIVATE
		return 3
	case 0x200: // WM_MOUSEMOVE
		if !a.tracking {
			a.tracking = true
			t := mouseTrack{Flags: 2, Window: window}
			t.Size = uint32(unsafe.Sizeof(t))
			trackMouse.Call(uintptr(unsafe.Pointer(&t)))
		}
		a.popup.Hover = a.popup.Hit(where())
		shape := uintptr(32512) // arrow
		if a.popup.Hover != "" {
			shape = 32649 // hand
		}
		cursor, _, _ := loadCursor.Call(0, shape)
		setCursor.Call(cursor)
		return 0
	case 0x2a3: // WM_MOUSELEAVE
		a.tracking, a.popup.Hover = false, ""
		return 0
	case 0x202: // WM_LBUTTONUP
		switch a.popup.Hit(where()) {
		case "Hide":
			a.popup.Hide()
		case "Show file":
			if row := a.popup.Newest(); row != nil {
				go showFile(row.Path())
			}
		}
		return 0
	case 0x10: // WM_CLOSE: the installer or uninstaller asks it to leave
		a.quit()
		return 0
	case uintptr(a.trayAgain): // Explorer restarted
		a.tray(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(window, message, w, l)
	return r
}

func main() {
	runtime.LockOSThread()
	_, err := windows.CreateMutex(nil, false, utf16("DownloadTracker.OneInstance"))
	if err == windows.ERROR_ALREADY_EXISTS {
		return
	}
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	app.settings = loadSettings()
	app.fonts = fallbackFonts()
	app.prepare(currentScale())
	app.popup.Still = !systemFlag(0x1042)

	module, _, _ := getModuleHandle.Call(0)
	class := windowClass{Proc: windows.NewCallback(app.handle), Instance: module, Name: utf16("DownloadTracker")}
	class.Size = uint32(unsafe.Sizeof(class))
	registerClass.Call(uintptr(unsafe.Pointer(&class)))
	again, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))
	app.trayAgain = uint32(again)
	// Layered, on top, never active, and not in the taskbar.
	const style = 0x80000 | 0x8 | 0x8000000 | 0x80
	app.window, _, err = createWindow.Call(style, uintptr(unsafe.Pointer(class.Name)), uintptr(unsafe.Pointer(utf16(appName))),
		0x80000000, 0, 0, 0, 0, 0, 0, module, 0)
	if app.window == 0 {
		fail("The popup could not be made: " + err.Error())
	}
	app.tray(0)
	go app.watch()

	var m windowMsg
	for {
		r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
