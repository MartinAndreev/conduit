package tray

import (
	"fmt"
	"image"
	"os"
	"strings"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

// The icon is a StatusNotifierItem and its menu a dbusmenu. The desktop asks for them
// over D-Bus and draws them itself.
const (
	watcherName  = "org.kde.StatusNotifierWatcher"
	watcherPath  = "/StatusNotifierWatcher"
	itemPath     = "/StatusNotifierItem"
	itemIface    = "org.kde.StatusNotifierItem"
	menuPath     = "/MenuBar"
	menuIface    = "com.canonical.dbusmenu"
	firstLineID  = 1 << 16
	ownerChanged = "org.freedesktop.DBus.NameOwnerChanged"
)

type pixmap struct {
	Width, Height int32
	// Data has the pixels as ARGB.
	Data []byte
}

type tooltip struct {
	IconName string
	Icon     []pixmap
	Title    string
	Text     string
}

// Icon is shown until Close.
type Icon struct {
	conn     *dbus.Conn
	name     string
	menu     menu
	revision atomic.Uint32
}

// Available tells whether the desktop shows such icons. GNOME does not without an extension.
func Available() bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()
	shown, err := conn.Object(watcherName, watcherPath).GetProperty(watcherName + ".IsStatusNotifierHostRegistered")
	if err != nil {
		return false
	}
	yes, _ := shown.Value().(bool)
	return yes
}

func Show(name string, icon []byte, groups [][]Item, on Handler) (*Icon, error) {
	picture, err := decode(icon)
	if err != nil {
		return nil, err
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	i := &Icon{conn: conn, name: fmt.Sprintf("%s-%d-1", itemIface, os.Getpid())}
	i.menu.set(groups)
	if err := i.publish(name, picture, on); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return i, nil
}

func (i *Icon) publish(name string, picture image.Image, on Handler) error {
	var pixmaps []pixmap
	for _, size := range []int{22, 32, 48} {
		pixmaps = append(pixmaps, argb(scaled(picture, size)))
	}
	constant := func(value any) *prop.Prop { return &prop.Prop{Value: value, Emit: prop.EmitFalse} }
	if _, err := prop.Export(i.conn, itemPath, prop.Map{itemIface: {
		"Category":   constant("ApplicationStatus"),
		"Id":         constant(strings.ToLower(name)),
		"Title":      constant(name),
		"Status":     constant("Active"),
		"WindowId":   constant(int32(0)),
		"IconName":   constant(""),
		"IconPixmap": constant(pixmaps),
		"ToolTip":    constant(tooltip{Title: name}),
		"ItemIsMenu": constant(false),
		"Menu":       constant(dbus.ObjectPath(menuPath)),
	}}); err != nil {
		return err
	}
	if _, err := prop.Export(i.conn, menuPath, prop.Map{menuIface: {
		"Version":       constant(uint32(3)),
		"TextDirection": constant("ltr"),
		"Status":        constant("normal"),
		"IconThemePath": constant([]string{}),
	}}); err != nil {
		return err
	}
	if err := i.conn.Export(itemCalls{on.Open}, itemPath, itemIface); err != nil {
		return err
	}
	if err := i.conn.Export(menuCalls{i, on.Item}, menuPath, menuIface); err != nil {
		return err
	}
	if _, err := i.conn.RequestName(i.name, dbus.NameFlagDoNotQueue); err != nil {
		return err
	}
	// The desktop forgets its icons when its panel starts again.
	if err := i.conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, watcherName)); err != nil {
		return err
	}
	changes := make(chan *dbus.Signal, 8)
	i.conn.Signal(changes)
	go func() {
		for change := range changes {
			if change.Name != ownerChanged || len(change.Body) != 3 {
				continue
			}
			if owner, _ := change.Body[2].(string); owner != "" {
				_ = i.register()
			}
		}
	}()
	return i.register()
}

func (i *Icon) register() error {
	return i.conn.Object(watcherName, watcherPath).Call(watcherName+".RegisterStatusNotifierItem", 0, i.name).Err
}

func (i *Icon) SetMenu(groups [][]Item) {
	i.menu.set(groups)
	_ = i.conn.Emit(menuPath, menuIface+".LayoutUpdated", i.revision.Add(1), int32(0))
}

func (i *Icon) Close() { _ = i.conn.Close() }

func argb(picture *image.NRGBA) pixmap {
	size := picture.Bounds().Dx()
	data := make([]byte, 0, len(picture.Pix))
	for at := 0; at < len(picture.Pix); at += 4 {
		data = append(data, picture.Pix[at+3], picture.Pix[at], picture.Pix[at+1], picture.Pix[at+2])
	}
	return pixmap{Width: int32(size), Height: int32(size), Data: data}
}

// itemCalls is what the desktop calls on the icon.
type itemCalls struct{ open func() }

func (c itemCalls) Activate(_, _ int32) *dbus.Error {
	go c.open()
	return nil
}
func (c itemCalls) SecondaryActivate(x, y int32) *dbus.Error { return c.Activate(x, y) }
func (itemCalls) ContextMenu(_, _ int32) *dbus.Error         { return nil }
func (itemCalls) Scroll(int32, string) *dbus.Error           { return nil }

type node struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type nodeProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

type menuEvent struct {
	ID   int32
	Type string
	Data dbus.Variant
	Time uint32
}

// menuCalls is what the desktop calls on the menu.
type menuCalls struct {
	icon *Icon
	item func(id int)
}

// rows has the lines between the groups too.
func (c menuCalls) rows() []node {
	var rows []node
	for at, group := range c.icon.menu.get() {
		if at > 0 {
			rows = append(rows, node{ID: int32(firstLineID + at), Props: map[string]dbus.Variant{"type": dbus.MakeVariant("separator")}, Children: []dbus.Variant{}})
		}
		for _, item := range group {
			// One underscore would mark the letter after it.
			label := strings.ReplaceAll(item.Title, "_", "__")
			rows = append(rows, node{ID: int32(item.ID), Props: map[string]dbus.Variant{"label": dbus.MakeVariant(label)}, Children: []dbus.Variant{}})
		}
	}
	return rows
}

func (c menuCalls) root() node {
	root := node{Props: map[string]dbus.Variant{"children-display": dbus.MakeVariant("submenu")}, Children: []dbus.Variant{}}
	for _, row := range c.rows() {
		root.Children = append(root.Children, dbus.MakeVariant(row))
	}
	return root
}

func (c menuCalls) GetLayout(parent, depth int32, _ []string) (uint32, node, *dbus.Error) {
	revision := c.icon.revision.Load()
	if parent == 0 {
		root := c.root()
		if depth == 0 {
			root.Children = []dbus.Variant{}
		}
		return revision, root, nil
	}
	for _, row := range c.rows() {
		if row.ID == parent {
			return revision, row, nil
		}
	}
	return revision, node{}, dbus.MakeFailedError(fmt.Errorf("no item %d", parent))
}

func (c menuCalls) GetGroupProperties(ids []int32, _ []string) ([]nodeProps, *dbus.Error) {
	wanted := map[int32]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	found := []nodeProps{}
	for _, row := range append([]node{c.root()}, c.rows()...) {
		if len(ids) == 0 || wanted[row.ID] {
			found = append(found, nodeProps{row.ID, row.Props})
		}
	}
	return found, nil
}

func (c menuCalls) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	for _, row := range append([]node{c.root()}, c.rows()...) {
		if value, has := row.Props[name]; row.ID == id && has {
			return value, nil
		}
	}
	return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("item %d has no %q", id, name))
}

func (c menuCalls) Event(id int32, kind string, _ dbus.Variant, _ uint32) *dbus.Error {
	if kind == "clicked" && id > 0 && id < firstLineID {
		go c.item(int(id))
	}
	return nil
}

func (c menuCalls) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, event := range events {
		_ = c.Event(event.ID, event.Type, event.Data, event.Time)
	}
	return []int32{}, nil
}

func (menuCalls) AboutToShow(int32) (bool, *dbus.Error) { return false, nil }

func (menuCalls) AboutToShowGroup([]int32) (changed, unknown []int32, _ *dbus.Error) {
	return []int32{}, []int32{}, nil
}
