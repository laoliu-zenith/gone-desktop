package shell

import "lumen/core"

// XKB/keysym values for the keys the shell cares about. Input comes from the
// compositor with both an evdev code and a translated keysym; shortcuts match
// on the keysym so they stay independent of the physical keyboard layout.
const (
	keyBackspace uint32 = 0xff08
	keyTab       uint32 = 0xff09
	keyReturn    uint32 = 0xff0d
	keyEscape    uint32 = 0xff1b
	keyDelete    uint32 = 0xffff
	keyHome      uint32 = 0xff50
	keyLeft      uint32 = 0xff51
	keyUp        uint32 = 0xff52
	keyRight     uint32 = 0xff53
	keyDown      uint32 = 0xff54
	keyPageUp    uint32 = 0xff55
	keyPageDown  uint32 = 0xff56
	keyEnd       uint32 = 0xff57
	keyAltL      uint32 = 0xffe9
	keyAltR      uint32 = 0xffea
	keySuperL    uint32 = 0xffeb
	keySuperR    uint32 = 0xffec
	keyCtrlL     uint32 = 0xffe3
	keyCtrlR     uint32 = 0xffe4
)

// action is a high-level shell command produced by a global shortcut.
type action int

const (
	actionNone action = iota
	actionLauncher
	actionSwitcher
	actionNotifications
	actionSettings
	actionLock
	actionWorkspaceNext
	actionWorkspacePrev
	actionOverview
	actionStore
	actionClose
)

// keyPress reports whether e is a key-down event.
func keyPress(e core.Event) bool {
	return e.Kind == core.EventKey && e.Key.State == core.KeyPressed
}

// keyRelease reports whether e is a key-up event.
func keyRelease(e core.Event) bool {
	return e.Kind == core.EventKey && e.Key.State == core.KeyReleased
}

// shortcut maps a key-down event to a shell action. It returns actionNone
// when the event is not a registered global shortcut.
func shortcut(k core.KeyEvent) action {
	if k.State != core.KeyPressed {
		return actionNone
	}
	m := k.Mods &^ core.ModCaps
	switch {
	// Ctrl+Alt+Delete -> lock the screen.
	case m == core.ModControl|core.ModAlt && k.Key == keyDelete:
		return actionLock
	// Super+A -> application marketplace.
	case m == core.ModSuper && k.Key == 'a':
		return actionStore
	// Super+N -> notification center, Super+S -> settings.
	case m == core.ModSuper && k.Key == 'n':
		return actionNotifications
	case m == core.ModSuper && k.Key == 's':
		return actionSettings
	// Alt+Tab -> window switcher.
	case m == core.ModAlt && k.Key == keyTab:
		return actionSwitcher
	// Ctrl+Alt+Left/Right -> switch workspace.
	case m == core.ModControl|core.ModAlt && k.Key == keyRight:
		return actionWorkspaceNext
	case m == core.ModControl|core.ModAlt && k.Key == keyLeft:
		return actionWorkspacePrev
	// Super+PageUp/Down is an alternative workspace shortcut.
	case m == core.ModSuper && k.Key == keyPageDown:
		return actionWorkspaceNext
	case m == core.ModSuper && k.Key == keyPageUp:
		return actionWorkspacePrev
	// Bare Super opens the launcher. Some input stacks set the ModSuper bit
	// only after the press event, so accept both states here.
	case (k.Key == keySuperL || k.Key == keySuperR) && m&^core.ModSuper == 0:
		return actionLauncher
	}
	return actionNone
}

// isAltKey reports whether k is either Alt key.
func isAltKey(k core.KeyEvent) bool { return k.Key == keyAltL || k.Key == keyAltR }

// isSuperKey reports whether k is either Super key.
func isSuperKey(k core.KeyEvent) bool { return k.Key == keySuperL || k.Key == keySuperR }

// isNavKey reports whether k is one of the arrow keys used for list movement.
func isNavKey(k uint32) bool {
	switch k {
	case keyUp, keyDown, keyLeft, keyRight:
		return true
	}
	return false
}
