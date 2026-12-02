#!/bin/sh
# "start" pauses the Kindle UI while the deck runs, "fullscreen" stops it entirely, "stop" ends the deck.
DIR=/mnt/us/macrodeck
LOG="$DIR/macrodeck.log"

# Signals every process whose name starts with $2; comm names are cut to 15 characters, so killall misses some.
signal_ui() {
	for p in /proc/[0-9]*; do
		case "$(cat "$p/comm" 2>/dev/null)" in
			"$2"*) kill "-$1" "${p#/proc/}" 2>/dev/null && echo "$(date) $1 ${p#/proc/} $(cat "$p/comm")" >>"$DIR/ui.log" ;;
		esac
	done
}

killall macrodeck-kindle 2>/dev/null
[ "$1" = "stop" ] && exit 0

chmod +x "$DIR/macrodeck-kindle"
(
	if [ "$1" = "fullscreen" ]; then
		stop lab126_gui >/dev/null 2>&1
	else
		# A paused framework and status bar cannot draw over the deck; both resume below whatever happens.
		lipc-set-prop com.lab126.pillow disableEnablePillow disable 2>/dev/null
		sleep 1
		ps >"$DIR/ps.log" 2>&1
		# JunoStatusBarDrawer draws the status bar and cvm is the older framework. KPPMainApp (home and
		# library) does not survive a pause, so the client repaints whatever it draws over the deck instead.
		for ui in JunoStatusBar cvm; do signal_ui STOP "$ui"; done
	fi

	cd "$DIR" && ./macrodeck-kindle -config "$DIR/config.json" >"$LOG" 2>&1

	if [ "$1" = "fullscreen" ]; then
		start lab126_gui >/dev/null 2>&1
	else
		# Also resumes processes an older version of this script paused.
		for ui in cvm JunoStatusBar pillowd KPPMainApp; do signal_ui CONT "$ui"; done
		lipc-set-prop com.lab126.pillow disableEnablePillow enable 2>/dev/null
		eips -c -f
		lipc-set-prop com.lab126.appmgrd start app://com.lab126.booklet.home 2>/dev/null
	fi
) >/dev/null 2>&1 &
