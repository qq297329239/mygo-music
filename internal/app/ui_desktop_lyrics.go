package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
)

// The desktop lyrics: a bar of the song's words above the taskbar, frameless,
// transparent, on top of everything and passed through by the pointer. It
// shows the app's own lyrics, a line at a time as they are sung, each word
// lighting from the color to come to the color sung. The listener sets its
// font, its size and its colors, has it sit on the taskbar itself, and
// unlocks it to move and resize it by hand.

// desktopLyricsW is the floating bar's width, shrunk on a narrow display.
const desktopLyricsW = 920

// controlsH is how tall the panel of controls stands over the bar, opened
// over it as the pointer comes over the bar.
const controlsH = 36

// pointerWatch is told on the main thread whether the pointer is over the
// bar, which the shell has to be asked of while the window passes the
// pointer through. It is set by the bar; tests replace it.
var pointerWatch func(in bool)

// desktopLyrics is that bar. Its window is hidden until its setting and the
// lyrics both ask for it, as sync sees on the main thread.
type desktopLyrics struct {
	a         *app
	win       *mygo.Window // nil in tests, which drive shown themselves
	shown     bool         // whether the bar shows, as it last asked
	hover     bool         // whether the panel of controls is open over it
	scrub     scrubState   // the panel's bar, seeking once let go
	busy      time.Time    // the listener dragging the bar, as last heard of
	w, h      int          // the window's size as last placed, 0 before that
	applying  bool         // placing it itself, not by the listener's hand
	saveTimer *time.Timer  // debounces keeping the bar's place as it's dragged
}

// newDesktopLyrics makes the bar, hidden until lyrics come.
func newDesktopLyrics(a *app) *desktopLyrics {
	d := &desktopLyrics{a: a}
	x, y, w, h := d.place()
	d.w, d.h = w, h
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         Tf("%s Desktop Lyrics", mygo.App.Name()),
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		DisableShadow: true,
		DisableResize: true,
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		X:             x,
		Y:             y,
		Width:         w,
		Height:        h,
		Content:       ui.View(d.view),
	})
	// Closed, it stays until the app quits: the setting and the lyrics decide
	// when it shows, in sync.
	hideWindowBorder(d.win.NativeHandle())
	d.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
		}
	})
	d.win.SetIgnoreMouseEvents(true) // nothing to click: the pointer passes through
	// The panel of controls over the bar opens as the pointer comes over the
	// bar, which only the shell can see while the window passes the pointer
	// through.
	pointerWatch = d.pointerOver
	d.applyMode()
	// Moved or resized by hand, the bar keeps where it is left for the next
	// run, once the listener stops dragging it.
	d.win.OnResize(d.movedPlace)
	d.win.OnMove(d.movedPlace)
	mygo.Screen.OnDisplaysChanged(func() {
		d.applySettings()
	})
	return d
}

// place says where the bar sits: on the taskbar itself when asked and not
// left somewhere else by hand, where the listener left it, else floating at
// the foot of the work area.
func (d *desktopLyrics) place() (x, y, w, h int) {
	s := &d.a.settings
	disp := mygo.Screen.PrimaryDisplay()
	wa := disp.WorkArea
	// The window stands the panel of controls taller than the bar: the panel
	// shows over that room as the pointer comes over it, drawn there.
	if s.DesktopLyricsTaskbar && (!s.DesktopLyricsUnlocked || s.DesktopLyricsW == 0 || s.DesktopLyricsH == 0) {
		if tx, ty, tw, th, ok := taskbarRect(disp.Bounds, wa); ok {
			return tx, ty, tw, th + controlsH
		}
		// A taskbar beside the work, above it, or hidden until the pointer
		// asks leaves no strip to sit on; float as ever instead.
	}
	if s.DesktopLyricsW > 0 && s.DesktopLyricsH > 0 {
		w, h = s.DesktopLyricsW, s.DesktopLyricsH+controlsH
		// To the edge of the screen, not the work area: the bar may be left
		// on the taskbar, which the work area leaves out.
		x = min(max(s.DesktopLyricsX, disp.Bounds.X), disp.Bounds.X+disp.Bounds.Width-w)
		y = min(max(s.DesktopLyricsY, disp.Bounds.Y), disp.Bounds.Y+disp.Bounds.Height-h)
		return
	}
	w = min(desktopLyricsW, wa.Width-32)
	h = barHeight(s.DesktopLyricsSize, s.DesktopLyricsSingle || s.DesktopLyricsTaskbar) + controlsH
	x = wa.X + (wa.Width-w)/2
	y = wa.Y + wa.Height - h - 6
	return
}

// taskbarRect is the strip the taskbar sits on: below the work area, wide as
// the display and tall as the taskbar. It answers ok false with no strip to
// sit on, as when the taskbar is beside the work or above it.
func taskbarRect(bounds, wa mygo.Rectangle) (x, y, w, h int, ok bool) {
	x, y = wa.X, wa.Y+wa.Height
	w, h = wa.Width, bounds.Y+bounds.Height-y
	if h < 28 || wa.Width <= 0 {
		return 0, 0, 0, 0, false
	}
	return x, y, w, h, true
}

// barHeight is how tall the floating bar stands at a font size: room for the
// line sung, and for the second line under it unless it shows one.
func barHeight(size int, single bool) int {
	size = max(size, 12)
	h := size*3/2 + max(10, size*6/10)*3/2 + 22
	if single {
		h = size*3/2 + 26
	}
	return min(max(h, 40), 160)
}

// applySettings puts the window as its settings ask, as they or the displays
// change: where it sits, how big, and whether it takes the pointer.
func (d *desktopLyrics) applySettings() {
	if d.win == nil {
		return
	}
	d.applying = true // its own moves are not the listener's
	defer func() { d.applying = false }()
	x, y, w, h := d.place()
	d.w, d.h = w, h
	d.win.SetSize(w, h)
	d.win.SetPosition(x, y)
	d.applyMode()
}

// applyMode takes the pointer while the bar floats unlocked, on the taskbar
// or off it, to move it by its face and resize it by its edges; locked, the
// pointer passes through as ever.
func (d *desktopLyrics) applyMode() {
	if d.win == nil {
		return
	}
	free := d.a.settings.DesktopLyricsUnlocked
	d.win.SetIgnoreMouseEvents(!free)
	d.win.SetResizable(free)
	if free {
		// No smaller than the panel of controls over the words: dragging it
		// any smaller only cuts what shows.
		d.win.SetMinimumSize(360, controlsH+40)
		// Resizing brings the frame DWM draws back: hide it once more.
		hideWindowBorder(d.win.NativeHandle())
	}
}

// movedPlace keeps where the listener leaves the bar, saved once they stop
// dragging it. A drag of the bar with the panel of controls open is a drag of
// the bar just the same: the window it moves is the panel's too, taller and
// higher than the bar by the panel.
func (d *desktopLyrics) movedPlace() {
	s := &d.a.settings
	if d.win == nil || d.applying || !s.DesktopLyricsUnlocked {
		return
	}
	d.busy = time.Now()
	d.w, d.h = d.win.Size()
	if d.saveTimer != nil {
		d.saveTimer.Stop()
	}
	d.saveTimer = time.AfterFunc(500*time.Millisecond, func() {
		mygo.RunOnMain(d.savePlace)
	})
}

// barRect is the bar's own place in its window: the window stands it over the
// room the panel of controls takes above it, drawn there only as the pointer
// comes over it.
func (d *desktopLyrics) barRect() (x, y, w, h int) {
	x, y = d.win.Position()
	w, h = d.win.Size()
	y += controlsH
	h -= controlsH
	return
}

// savePlace writes the bar's place to the settings, there for the next run.
func (d *desktopLyrics) savePlace() {
	if d.win == nil {
		return
	}
	s := &d.a.settings
	s.DesktopLyricsX, s.DesktopLyricsY, s.DesktopLyricsW, s.DesktopLyricsH = d.barRect()
	s.save()
}

// sync shows the bar when its setting and the lyrics both ask for it, and
// hides it when either goes. It says whether the bar shows now.
func (d *desktopLyrics) sync() bool {
	lines, ok := d.a.pl.Lyrics()
	want := d.a.settings.DesktopLyrics && ok && len(lines) > 0
	if want == d.shown {
		return want
	}
	d.shown = want
	if d.win != nil {
		if want {
			d.win.ShowInactive() // without taking the focus
			// Again: the taskbar is on top too, and may have come above.
			d.win.SetAlwaysOnTop(true)
			// And the shell's windows rise over the bar whenever they are
			// worked: watch, and keep the bar on top of them all.
			keepOnTop(d.win.NativeHandle(), true)
		} else {
			if d.hover {
				d.pointerOver(false) // the window goes back where it was placed
			}
			d.win.Hide()
			keepOnTop(0, false)
		}
	}
	return want
}

// pointerOver shows the panel of controls over the bar, or hides it, as the
// pointer comes over the window or leaves it. The window stands the room for
// it already; only what it draws, and the pointer it takes, change, so the
// window is asked to draw again for what changed. A drag of the bar opens
// nothing: the panel flashing in as the drag begins only distracts. Called on
// the main thread.
func (d *desktopLyrics) pointerOver(in bool) {
	if in && time.Since(d.busy) < 400*time.Millisecond {
		return // the listener is dragging the bar
	}
	if d.win == nil || !d.shown || d.hover == in {
		return
	}
	d.hover = in
	if in {
		d.win.SetIgnoreMouseEvents(false) // the panel takes the pointer
	} else {
		free := d.a.settings.DesktopLyricsUnlocked
		d.win.SetIgnoreMouseEvents(!free)
	}
	d.win.Invalidate() // the panel comes, or goes, as the pointer does
}

// close turns the bar off by hand: the setting that shows it goes off with
// it, as the switch in the settings shows.
func (d *desktopLyrics) close() {
	d.pointerOver(false) // the window goes back where it was placed
	d.a.settings.DesktopLyrics = false
	d.a.changed() // saves, and hides the bar, and redraws the settings' switch
}

// controls draws the panel that opens over the bar: the song's name and who
// sings it, how far it has come and how long it is with a bar to seek by,
// and the buttons to skip, to pause, to open the settings, and to close the
// bar itself.
func (d *desktopLyrics) controls(c *ui.Context) {
	pl := d.a.pl
	cur := pl.Current()
	name, by := "", ""
	if cur != nil {
		name = cur.Name
		if len(cur.Artists) > 0 {
			by = cur.Artists[0].Name
		}
	}
	pos, dur := pl.Position(), pl.Duration()
	// The panel sits over the bar, over whatever is under the bar, to read
	// as one piece with it: the song and where it has come, all in a line.
	ui.Box(c.Key("controls")).Absolute().Left(0).Right(0).Top(0).Height(controlsH).
		Radius(10).Background(ui.RGBA(12, 12, 16, 0.85)).
		Padding(4, 10, 4, 10).Children(func() {
		ui.Row(c.Key("panel")).Fill().AlignItems(ui.Center).Gap(12).Children(func() {
			// The song's name and who sings it in one, taking the width it
			// needs and the panel has: a line wider than the room it is
			// given runs through it, as a ticker does. Drawing it here,
			// rather than as text in the layout, is what knows the room's
			// width, after the layout hands it out.
			song := name
			if by != "" {
				song = name + " - " + by
			}
			// Measured as the painter draws it, size for size, so the line's
			// width and height are the room it needs.
			songW, songH := c.MeasureText(0, ui.Span{Text: song, Size: 12.5})
			// The line sits at the left as wide as it is, to a point, and
			// past that runs through the room it has, as a ticker does.
			// The height it is measured to, too, for a box with nothing in
			// it is not laid out tall enough to hold what is drawn in it.
			// A touch wider than measured, for a rasterized line can come out
			// a hair wider than the measurement and lose its last stroke's
			// edge to the clip.
			ui.Box(c.Key("info")).Width(min(songW+2, 420)).Height(songH).Shrink(1).MinWidth(40).Draw(func(p *ui.Painter, r ui.Rect) {
				// The line's top, for the painter draws from there, set for
				// its height to sit in the middle of the room.
				x, y := r.X, r.Y+(r.H-songH)/2
				draw := func(off float32) {
					p.Clip(r, 0, func() { p.Text(x-off, y, song, 12.5, white) })
				}
				if over := songW - r.W; over > 2 {
					p.After(50 * time.Millisecond)
					draw(marquee(p.Now(), over))
					return
				}
				draw(0)
			})
			// Where the song is, with the bar to take it elsewhere, growing
			// into whatever width the line before leaves (Fill would ask
			// for the whole row, squeezing the line off it).
			ui.Row(c.Key("progress")).Grow(1).Shrink(1).MinWidth(90).AlignItems(ui.Center).Gap(7).Children(func() {
				ui.Text(c.Key("at"), clock(pos)).FontSize(10.5).FontWeight(500).
					TextColor(white.Alpha(0.55)).FontFeatures("tnum")
				st := &d.scrub
				sec := dur.Seconds()
				if !st.active && !st.held {
					st.v = pos.Seconds()
				}
				s := ui.SliderBase(c.Key("scrub"), &st.v, 0, max(sec, 1)).Height(16).Fill().
					FocusRing(false).Label(T("Progress")).Cursor(ui.CursorPointer)
				// The press and its release come to the bar wherever the pointer is,
				// and go on to the slider, which follows the pointer.
				s.HandleInput(func(ev ui.InputEvent) bool {
					switch ev.Kind {
					case ui.InputPointerDown:
						st.held = ev.Button == 0
					case ui.InputPointerUp:
						st.held = false
					}
					return false
				})
				switch {
				case st.held:
					st.active = true
				case st.active:
					st.active = false
					pl.Seek(secs(min(st.v, max(0, sec-1))))
				}
				track, fill := white.Alpha(0.2), d.playedColor()
				s.Draw(func(p *ui.Painter, r ui.Rect) {
					at := st.v
					if !st.active {
						at = pos.Seconds()
					}
					frac := clamp01(float32(at / max(sec, 1)))
					y := r.Y + r.H/2 - 2
					p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: 4}, track, 2)
					head := r.X + r.W*frac
					p.Fill(ui.Rect{X: r.X, Y: y, W: max(4, head-r.X), H: 4}, fill, 2)
					k := float32(0)
					if s.Hovered() || st.held {
						k = 10
					}
					if k > 0 {
						p.Fill(ui.Rect{X: head - k/2, Y: r.Y + r.H/2 - k/2, W: k, H: k}, white, k/2)
					}
				})
				ui.Text(c.Key("total"), clock(dur)).FontSize(10.5).FontWeight(500).
					TextColor(white.Alpha(0.55)).FontFeatures("tnum")
			})
			// And the buttons, tight together to leave the song and its bar
			// the width.
			ui.Row(c.Key("buttons")).Shrink(0).AlignItems(ui.Center).Gap(0).Children(func() {
				if panelButton(c.Key("prev"), iconPrev, 10, white, T("Previous")).Clicked() {
					pl.Prev()
				}
				if panelPlayButton(c.Key("play"), pl.Playing(), 10, white).Clicked() {
					pl.TogglePlay()
				}
				if panelButton(c.Key("next"), iconNext, 10, white, T("Next")).Clicked() {
					pl.Next()
				}
				if panelButton(c.Key("settings"), iconSettings, 10, white, T("Settings")).Clicked() {
					d.a.openSettings()
				}
				if panelButton(c.Key("close"), iconX, 10, white.Alpha(0.8), T("Close")).Clicked() {
					d.close()
				}
			})
		})
	})
}

// marquee is where a line too wide by over for the room it has stands in its
// run through: held a moment at each end, running across and back, at about
// 30 pixels a second.
func marquee(now time.Time, over float32) float32 {
	run := over/30 + 1.2 // seconds one way, holding 1.2 at each end
	cyc := 2 * float64(run)
	ph := math.Mod(float64(now.UnixMilli())/1000, cyc)
	if ph > float64(run) {
		ph = cyc - ph // on the way back
	}
	slide, span := ph-1.2, float64(max(run-2.4, 0.05))
	if slide <= 0 {
		return 0
	}
	if slide >= span {
		return over
	}
	return over * float32(slide/span)
}

// playedColor is what the sung words draw in: the listener's pick, or the
// theme's accent.
func (d *desktopLyrics) playedColor() ui.Color {
	if v, ok := parseHexColor(d.a.settings.DesktopLyricsPlayed); ok {
		return v
	}
	return d.a.pal.accent
}

// panelButton is the round button of the panel over the bar, tighter than
// the loose ones elsewhere: the song and its bar take the width.
func panelButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	b := panelRoundButton(c, size, color, label)
	b.Children(func() { ui.Icon(c, icon).Size(size, size) })
	return b
}

// panelPlayButton is panelButton that plays and pauses.
func panelPlayButton(c *ui.Context, playing bool, size float32, color ui.Color) ui.Element {
	b := panelRoundButton(c, size, color, T("Play/Pause"))
	b.Children(func() { playPause(c, b, playing, size) })
	return b
}

// panelRoundButton is the button of panelButton, without its icon.
func panelRoundButton(c *ui.Context, size float32, color ui.Color, label string) ui.Element {
	b := ui.ButtonBase(c).Size(size+8, size+8).Center().Radius(999).Label(label).TextColor(color)
	bg := ui.Transparent
	if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.14)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.88
	}
	b.AnimatePose(pose, ui.Snappy)
	return b
}

// pendingColor is what the words to come draw in: the listener's pick, or a
// translucent white.
func (d *desktopLyrics) pendingColor() ui.Color {
	if v, ok := parseHexColor(d.a.settings.DesktopLyricsPending); ok {
		return v
	}
	return white.Alpha(0.55)
}

// bgColor is what shows behind the words when asked: the listener's pick
// with its opacity, or a translucent black.
func (d *desktopLyrics) bgColor() ui.Color {
	v := ui.RGB(0, 0, 0)
	if got, ok := parseHexColor(d.a.settings.DesktopLyricsBgColor); ok {
		got.A = 255 // the opacity says how much shows through, not the pick
		v = got
	}
	op := d.a.settings.DesktopLyricsOpacity
	if op == 0 {
		op = 0.6
	}
	return v.Alpha(float32(op))
}

// parseHexColor reads a color written "#rgb", "#rgba", "#rrggbb" or
// "#rrggbbaa", saying whether it is one. Settings keep their colors as such
// strings, which the listener may edit by hand.
func parseHexColor(s string) (ui.Color, bool) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) != 3 && len(h) != 4 && len(h) != 6 && len(h) != 8 {
		return ui.Color{}, false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return ui.Color{}, false
		}
	}
	return ui.Hex("#" + h), true
}

// colorHex writes a color for the settings to keep.
func colorHex(v ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x%02x", v.R, v.G, v.B, v.A)
}

// wordColor is a word's color at pos: played once sung, pending before, and
// the mix across it as it sings.
func wordColor(played, pending ui.Color, pos, start, end time.Duration) ui.Color {
	switch {
	case pos >= end:
		return played
	case pos <= start:
		return pending
	}
	lit := clamp01(float32(pos-start) / float32(max(end-start, 50*time.Millisecond)))
	return pending.Mix(played, lit)
}

// lyricRows picks the bar's rows at a line: the line itself, and under it
// its translation, or else the line coming next. Nothing sings before the
// first line.
func lyricRows(lines []lyrics.Line, cur int) (main, sub string, translated bool) {
	if cur < 0 || cur >= len(lines) {
		return
	}
	main = lines[cur].Text
	if lines[cur].Translation != "" {
		return main, lines[cur].Translation, true
	}
	if cur+1 < len(lines) {
		sub = lines[cur+1].Text
	}
	return
}

// view draws the bar: the line being sung word by word from the color to
// come to the color sung, its translation or the next line under it, both
// shadowed to read over anything. A new line floats in.
func (d *desktopLyrics) view(c *ui.Context) {
	s := &d.a.settings
	free := s.DesktopLyricsUnlocked
	bg := ui.Transparent
	if s.DesktopLyricsBg {
		bg = d.bgColor()
	}
	c.Root().Background(bg)
	if !d.shown {
		return
	}
	pl := d.a.pl
	lines, _ := pl.Lyrics()
	pos := pl.Position()
	cur := lyrics.Index(lines, pos)
	if pl.Playing() && (len(lines) > 0 || d.hover) {
		// The words light and the lines turn over as the song plays, and the
		// panel over it shows where it has come.
		c.After(40 * time.Millisecond)
	}
	if d.hover {
		d.controls(c)
	}
	if cur < 0 {
		return // nothing sung yet
	}
	main, sub, translated := lyricRows(lines, cur)
	if s.DesktopLyricsSingle || s.DesktopLyricsTaskbar {
		sub = "" // the bar on the taskbar has no room for two lines
	}
	lang := lyrics.Lang(lines)
	subLang := c.Locale() // a translation is in the listener's language
	if !translated {
		subLang = lang
	}
	size := float32(max(s.DesktopLyricsSize, 12))
	if s.DesktopLyricsTaskbar && d.h > 0 {
		size = max(12, min(size, float32(d.h)-controlsH-14)) // fit the taskbar's strip
	}
	weight := s.DesktopLyricsWeight
	if weight == 0 {
		weight = 700
	}
	align, items := ui.Center, ui.Center
	if s.DesktopLyricsAlign == "left" {
		align, items = ui.Start, ui.Start
	}
	played, pending := d.playedColor(), d.pendingColor()
	// The roll springs from the line before to this one: as it settles, in
	// goes 1 (just changed) to 0 (in place).
	roll := ui.Box(c.Key("roll")).Fill().AnimateTo("at", float32(cur),
		ui.Animation{Spring: ui.SpringOptions{Duration: 400 * time.Millisecond}})
	in := clamp01(float32(cur) - roll)
	// The line sits at the foot of the window, under the room the panel of
	// controls takes above it.
	col := ui.Column(c.Key("col")).Absolute().Left(0).Right(0).Top(controlsH).Bottom(0).Center().
		AlignItems(items).Gap(6)
	if free {
		col.DragWindow() // the unlocked bar moves by its face
	} else {
		col.PassThrough()
	}
	col.Children(func() {
		font, subSize := s.DesktopLyricsFont, max(float32(10), size*6/10)
		line := ui.RichText(c.Key("line")).Lang(lang).
			FontSize(size).FontWeight(weight).
			TextColor(pending).
			TextShadow(0, 1, 6, ui.RGBA(0, 0, 0, 0.45)).
			TextAlign(align).SingleLine().Shrink(1).MinWidth(0).
			Translate(0, in*26)
		if font != "" {
			line.Font(font)
		}
		line.Children(func() {
			if words := lines[cur].Words; len(words) > 0 {
				for wi, wd := range words {
					ui.Text(c.Key(wi), wd.Text).
						TextColor(wordColor(played, pending, pos, wd.Start, wd.End))
				}
			} else {
				ui.Text(c.Key("plain"), main).TextColor(pending)
			}
		})
		if sub != "" {
			subText := ui.Text(c.Key("sub"), sub).Lang(subLang).
				FontSize(subSize).
				TextColor(pending.Alpha(0.7 * (1 - 0.45 * in))).
				TextShadow(0, 1, 4, ui.RGBA(0, 0, 0, 0.4)).
				TextAlign(align).SingleLine().Shrink(1).MinWidth(0).
				Translate(0, in*26)
			if font != "" {
				subText.Font(font)
			}
		}
	})
}
