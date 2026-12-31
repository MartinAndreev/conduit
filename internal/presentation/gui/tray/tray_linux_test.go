package tray

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

// panel is a desktop that shows icons.
type panel struct{ items chan string }

func (p panel) RegisterStatusNotifierItem(name string) *dbus.Error {
	p.items <- name
	return nil
}

// ownBus gives the test a D-Bus that nobody else has.
func ownBus(t *testing.T) {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon here")
	}
	cmd := exec.Command(daemon, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	address := make([]byte, 512)
	n, err := out.Read(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(string(address[:n])))
}

func startPanel(t *testing.T) (*dbus.Conn, panel) {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	p := panel{items: make(chan string, 4)}
	if err := conn.Export(p, watcherPath, watcherName); err != nil {
		t.Fatal(err)
	}
	if _, err := prop.Export(conn, watcherPath, prop.Map{watcherName: {"IsStatusNotifierHostRegistered": {Value: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	return conn, p
}

func next[T any](t *testing.T, from <-chan T, what string) (value T) {
	t.Helper()
	select {
	case value = <-from:
	case <-time.After(5 * time.Second):
		t.Fatalf("no %s", what)
	}
	return value
}

func TestIconOnTheDesktop(t *testing.T) {
	ownBus(t)
	if Available() {
		t.Fatal("a desktop without a place for icons is said to have one")
	}
	conn, desktop := startPanel(t)
	if !Available() {
		t.Fatal("the panel was not found")
	}
	picture, err := os.ReadFile("../../../../cmd/conduit-gui/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	opened, chosen := make(chan struct{}, 1), make(chan int, 1)
	icon, err := Show("Conduit", picture, [][]Item{{{1, "Open"}}, {{2, "Quit_all"}}}, Handler{
		Open: func() { opened <- struct{}{} },
		Item: func(id int) { chosen <- id },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer icon.Close()

	name := next(t, desktop.items, "registered icon")
	item, menuOf := conn.Object(name, itemPath), conn.Object(name, menuPath)
	var pictures []pixmap
	if err := item.StoreProperty(itemIface+".IconPixmap", &pictures); err != nil || len(pictures) != 3 || len(pictures[0].Data) != 22*22*4 {
		t.Fatalf("the picture: %v, %d sizes", err, len(pictures))
	}
	if err := item.Call(itemIface+".Activate", 0, int32(0), int32(0)).Err; err != nil {
		t.Fatal(err)
	}
	next(t, opened, "click on the icon")

	labels := func() []string {
		var revision uint32
		var root node
		if err := menuOf.Call(menuIface+".GetLayout", 0, int32(0), int32(-1), []string{}).Store(&revision, &root); err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, child := range root.Children {
			var row node
			if err := dbus.Store([]any{child.Value()}, &row); err != nil {
				t.Fatal(err)
			}
			if label, has := row.Props["label"]; has {
				found = append(found, label.Value().(string))
			} else {
				found = append(found, row.Props["type"].Value().(string))
			}
		}
		return found
	}
	if got := labels(); !reflect.DeepEqual(got, []string{"Open", "separator", "Quit__all"}) {
		t.Errorf("the menu is %q", got)
	}
	if err := menuOf.Call(menuIface+".Event", 0, int32(2), "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err; err != nil {
		t.Fatal(err)
	}
	if id := next(t, chosen, "click in the menu"); id != 2 {
		t.Errorf("the menu gave %d", id)
	}

	changes := make(chan *dbus.Signal, 4)
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(menuIface)); err != nil {
		t.Fatal(err)
	}
	conn.Signal(changes)
	icon.SetMenu([][]Item{{{1, "Отвори"}}})
	next(t, changes, "news about the menu")
	if got := labels(); !reflect.DeepEqual(got, []string{"Отвори"}) {
		t.Errorf("the new menu is %q", got)
	}

	// The panel starts again and has to get the icon again.
	if _, err := conn.ReleaseName(watcherName); err != nil {
		t.Fatal(err)
	}
	_, again := startPanel(t)
	if got := next(t, again.items, "icon in the new panel"); got != name {
		t.Errorf("%s came back as %s", name, got)
	}
}
