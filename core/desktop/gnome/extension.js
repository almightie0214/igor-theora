// Lets Theora, which runs on this computer for the same person, see and work their windows. It offers nothing to others: it only connects
// to Theora, through a socket that Theora opens in the folder of the session, and does what comes from there. Without Theora it does
// nothing.
import Clutter from 'gi://Clutter';
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import Meta from 'gi://Meta';
import Shell from 'gi://Shell';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';

Gio._promisify(Gio.SocketClient.prototype, 'connect_async');
Gio._promisify(Gio.DataInputStream.prototype, 'read_line_async');
Gio._promisify(Gio.OutputStream.prototype, 'write_all_async');
Gio._promisify(Shell.Screenshot, 'composite_to_stream');

const {PRESSED, RELEASED} = Clutter.KeyState;
const now = () => GLib.get_monotonic_time();
const {DOCK, DESKTOP, MENU, DROPDOWN_MENU, POPUP_MENU, TOOLTIP, COMBO, NOTIFICATION, DND, OVERRIDE_OTHER} = Meta.WindowType;
const popups = [MENU, DROPDOWN_MENU, POPUP_MENU, TOOLTIP, COMBO, NOTIFICATION, DND, OVERRIDE_OTHER];

export default class Theora {
    enable() {
        this._stop = new Gio.Cancellable();
        this._timers = new Set();
        const context = global.stage.context?.get_backend?.() ?? Clutter.get_default_backend();
        const seat = this._seat = context.get_default_seat();
        this._pointer = seat.create_virtual_device(Clutter.InputDeviceType.POINTER_DEVICE);
        this._keyboard = seat.create_virtual_device(Clutter.InputDeviceType.KEYBOARD_DEVICE);
        const path = GLib.build_filenamev([GLib.get_user_runtime_dir(), 'theora']);
        GLib.mkdir_with_parents(path, 0o700);
        const folder = Gio.File.new_for_path(path);
        this._monitor = folder.monitor_directory(Gio.FileMonitorFlags.NONE, null);
        this._monitor.connect('changed', (_, file, __, what) => {
            if (what === Gio.FileMonitorEvent.CREATED)
                this._connect(file, this._stop);
        });
        for (const info of folder.enumerate_children('standard::name', Gio.FileQueryInfoFlags.NONE, null))
            this._connect(folder.get_child(info.get_name()), this._stop);
    }

    disable() {
        this._stop.cancel();
        this._monitor.cancel();
        for (const timer of this._timers)
            GLib.source_remove(timer);
        this._stop = this._monitor = this._timers = this._seat = this._pointer = this._keyboard = null;
    }

    _wait(ms) {
        return new Promise(resolve => {
            const timers = this._timers;
            const timer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, ms, () => {
                timers.delete(timer);
                resolve();
                return GLib.SOURCE_REMOVE;
            });
            timers.add(timer);
        });
    }

    async _connect(file, stop) {
        if (!/^desktop-\d+\.sock$/.test(file.get_basename()))
            return;
        let connection;
        for (let tries = 0; !connection; tries++) {
            try {
                connection = await new Gio.SocketClient().connect_async(Gio.UnixSocketAddress.new(file.get_path()), stop);
            } catch {
                if (stop.is_cancelled() || tries === 10)
                    return; // A Theora that ended left it.
                await this._wait(100);
            }
        }
        try {
            const input = new Gio.DataInputStream({base_stream: connection.get_input_stream()});
            for (;;) {
                const [line] = await input.read_line_async(GLib.PRIORITY_DEFAULT, stop);
                if (line === null)
                    break;
                let answer;
                try {
                    const {do: what, with: args} = JSON.parse(new TextDecoder().decode(line));
                    answer = {gives: await this[`do_${what}`](...args) ?? null};
                } catch (error) {
                    answer = {error: String(error)};
                }
                await connection.get_output_stream().write_all_async(new TextEncoder().encode(`${JSON.stringify(answer)}\n`), GLib.PRIORITY_DEFAULT, stop);
            }
        } catch {
            // Theora ended, or the extension was turned off.
        } finally {
            connection.close(null);
        }
    }

    _actor(id) {
        const actor = global.get_window_actors().find(a => a.meta_window.get_id() === id);
        if (!actor)
            throw new Error(`no window ${id}`);
        return actor;
    }

    _window(id) {
        return this._actor(id).meta_window;
    }

    do_windows() {
        const here = global.workspace_manager.get_active_workspace(), tracker = Shell.WindowTracker.get_default();
        return global.get_window_actors().map(a => a.meta_window)
            .filter(w => w.located_on_workspace(here) && ![DOCK, DESKTOP].includes(w.get_window_type())).reverse().map(w => {
                const at = w.get_frame_rect(), full = w.get_buffer_rect();
                return {
                    id: w.get_id(), title: w.get_title() ?? '', pid: w.get_pid(), class: w.get_wm_class() ?? '',
                    name: tracker.get_window_app(w)?.get_name() ?? '',
                    at: [at.x, at.y, at.width, at.height], full: [full.x, full.y, full.width, full.height],
                    hidden: w.minimized, popup: popups.includes(w.get_window_type()),
                };
            });
    }

    do_state() {
        const [x, y, keys] = global.get_pointer();
        const idle = global.backend.get_core_idle_monitor().get_idletime();
        return {front: global.display.focus_window?.get_id() ?? 0, x, y, keys, idle};
    }

    do_under(x, y) {
        for (let a = global.stage.get_actor_at_pos(Clutter.PickMode.REACTIVE, x, y); a; a = a.get_parent()) {
            if (a instanceof Meta.WindowActor)
                return a.meta_window.get_id();
        }
        return 0;
    }

    async do_picture(id) {
        const actor = this._actor(id), window = actor.meta_window;
        const at = window.get_frame_rect(), full = window.get_buffer_rect();
        const texture = actor.paint_to_content(null).get_texture();
        // The window is drawn from the corner of what it or its shadow takes, and in more pixels on a fine screen.
        const [ok, box] = [true, actor.get_paint_box?.()];
        const left = box?.[0] ? box[1].x1 : full.x, top = box?.[0] ? box[1].y1 : full.y;
        const width = box?.[0] ? box[1].x2 - box[1].x1 : full.width;
        const fine = ok ? texture.get_width() / width : 1;
        const stream = Gio.MemoryOutputStream.new_resizable();
        await Shell.Screenshot.composite_to_stream(texture, Math.round((at.x - left) * fine), Math.round((at.y - top) * fine),
            Math.round(at.width * fine), Math.round(at.height * fine), 1, null, 0, 0, 1, stream);
        stream.close(null);
        return GLib.base64_encode(stream.steal_as_bytes().toArray());
    }

    async do_raise(id) {
        const window = this._window(id);
        if (Main.overview.visible) { // It is before all windows.
            Main.overview.hide();
            for (let i = 0; Main.overview.visible; i++) {
                if (i === 120)
                    throw new Error('the overview does not close');
                await this._wait(25);
            }
        }
        window.activate(global.get_current_time());
    }

    do_show(id) {
        const window = this._window(id);
        window.unminimize();
        window.lower();
    }

    do_back(above, focus) {
        for (const id of above.reverse())
            this._window(id).raise();
        if (focus)
            this._window(focus).activate(global.get_current_time());
    }

    async do_move(x, y) {
        // To push the pointer out of a corner of the screen would open the overview.
        this._seat.warp_pointer(x, y);
        this._pointer.notify_absolute_motion(now(), x, y);
        await this._wait(5);
    }

    async do_click(times) {
        for (let i = 0; i < times; i++) {
            this._pointer.notify_button(now(), Clutter.BUTTON_PRIMARY, Clutter.ButtonState.PRESSED);
            this._pointer.notify_button(now(), Clutter.BUTTON_PRIMARY, Clutter.ButtonState.RELEASED);
            await this._wait(20);
        }
    }

    async do_wheel(up) {
        for (let i = 0; i < 5; i++) {
            this._pointer.notify_discrete_scroll(now(), up ? Clutter.ScrollDirection.UP : Clutter.ScrollDirection.DOWN, Clutter.ScrollSource.WHEEL);
            await this._wait(10);
        }
    }

    do_chord(keys) {
        for (const key of keys)
            this._keyboard.notify_keyval(now(), key, PRESSED);
        for (const key of keys.reverse())
            this._keyboard.notify_keyval(now(), key, RELEASED);
    }

    async do_words(text) {
        if (Main.inputMethod.currentFocus) {
            Main.inputMethod.commit(text);
            return;
        }
        for (const letter of text) { // A program that runs under X11 has no input method here.
            const key = Clutter.unicode_to_keysym(letter.codePointAt(0));
            this._keyboard.notify_keyval(now(), key, PRESSED);
            this._keyboard.notify_keyval(now(), key, RELEASED);
            await this._wait(8);
        }
    }
}
