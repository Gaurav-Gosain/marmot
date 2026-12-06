package web

// EventKind says what an Event is.
type EventKind uint8

// The kinds of Event.
const (
	// PointerDown: a button went down, or a finger or pen touched the canvas.
	PointerDown EventKind = iota + 1
	// PointerMove: the pointer moved over the canvas, or anywhere during a
	// drag that started on it.
	PointerMove
	// PointerUp: the button, finger or pen went up.
	PointerUp
	// PointerCancel: the browser took the pointer over (a scroll or a zoom
	// gesture, for example).
	PointerCancel
	// Wheel: the wheel turned, or a touchpad scrolled, over the canvas.
	Wheel
	// KeyDown: a key went down while the canvas had the focus. A key held
	// down repeats it, with Repeat set.
	KeyDown
	// KeyUp: a key went up while the canvas had the focus.
	KeyUp
)

func (k EventKind) String() string {
	switch k {
	case PointerDown:
		return "PointerDown"
	case PointerMove:
		return "PointerMove"
	case PointerUp:
		return "PointerUp"
	case PointerCancel:
		return "PointerCancel"
	case Wheel:
		return "Wheel"
	case KeyDown:
		return "KeyDown"
	case KeyUp:
		return "KeyUp"
	}
	return "EventKind(?)"
}

// Event is one input event of the program's canvas.
type Event struct {
	Kind EventKind
	// X and Y are the position of the pointer in the canvas, in device
	// pixels (the units of CanvasSize): 0, 0 is the top left corner. Key
	// events have the last position of the pointer.
	X, Y float64
	// Button is the button that changed, for PointerDown and PointerUp: 0
	// the main button (the left button, a finger, a pen), 1 the middle
	// button, 2 the secondary button (the right button). It is -1 for
	// the other kinds.
	Button int
	// Buttons are the buttons that are down: 1 the main button, 2 the
	// secondary button, 4 the middle button.
	Buttons int
	// PointerID tells pointers apart: each finger of a touch has its own.
	PointerID int
	// PointerType is "mouse", "touch" or "pen".
	PointerType string
	// DX and DY are the scroll of a Wheel event, in pixels: DY > 0 scrolls
	// down.
	DX, DY float64
	// Key is the key of a KeyDown or KeyUp event as the browser names it
	// (KeyboardEvent.key): "a", "A", " ", "ArrowLeft", "Enter". Code is
	// the place of the key on the keyboard, the same for every layout
	// (KeyboardEvent.code): "KeyA", "Space", "ArrowLeft".
	Key, Code string
	// The modifier keys that were down.
	Shift, Ctrl, Alt, Meta bool
	// Repeat is set on a KeyDown that a held key repeats.
	Repeat bool
}
