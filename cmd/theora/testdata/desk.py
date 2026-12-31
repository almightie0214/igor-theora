# A window whose title tells what was done in it: a button, one to delete, a field, a choice and a place where there is nothing to be
# told of. A file tells whether it has the focus.
import sys

import gi

gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
from gi.repository import Gdk, GLib, Gtk  # noqa: E402

program, title, state = sys.argv[1:]
GLib.set_prgname(program)
Gdk.set_program_class(program)
window = Gtk.Window(title=title, default_width=500, default_height=400)
window.connect("destroy", Gtk.main_quit)


def shown(*_):
    print("shown", flush=True)


def focus(*_):
    with open(state, "w") as f:
        f.write("active" if window.is_active() else "inactive")


window.connect("notify::is-active", focus)
if program != "person":
    window.set_focus_on_map(False)
    did = {"counted": 0, "deleted": 0, "touched": 0}

    def tell(*_):
        window.set_title(f"{title} " + " ".join(f"{k}={v}" for k, v in did.items()) + f" text={field.get_text()}")

    def add(what, by):
        did[what] += by
        tell()

    def touched(_, event):
        by = {Gdk.EventType.BUTTON_PRESS: 1, Gdk.EventType._2BUTTON_PRESS: 9}.get(event.type, 0)
        add("touched", by)

    place = Gtk.Fixed()
    ground = Gtk.EventBox()
    ground.connect("button-press-event", touched)
    paint = Gtk.CssProvider()
    paint.load_from_data(b"* { background: rgb(230, 120, 20) }")
    ground.get_style_context().add_provider(paint, Gtk.STYLE_PROVIDER_PRIORITY_USER)
    ground.add(place)
    window.add(ground)
    count, delete, field, choice = Gtk.Button(label="Count"), Gtk.Button(label="Delete"), Gtk.Entry(), Gtk.ComboBoxText()
    count.connect("clicked", lambda *_: add("counted", 1))
    delete.connect("clicked", lambda *_: add("deleted", 1))
    field.connect("changed", tell)
    for name in ("Red", "Green"):
        choice.append_text(name)
    choice.connect("changed", lambda *_: window.set_title(f"{title} counted=0 chosen={choice.get_active_text()}"))
    for thing, x, y, width, height in ((count, 20, 20, 160, 40), (delete, 200, 20, 160, 40), (field, 20, 80, 340, 30), (choice, 20, 130, 160, 30)):
        thing.set_size_request(width, height)
        place.put(thing, x, y)
    tell()
window.connect("map-event", shown)
window.show_all()
Gtk.main()
