#!/bin/bash
# Callback Front Screen Editor: sends all sound to USB headphones or a USB DAC
# while one is plugged in, and back to the phone when it is unplugged.
LIMIT=${LIMIT:-50}
CARDS=${CB_CARDS:-/proc/asound/cards}
S=usb_dac
have_sink() { pactl list short sinks 2>/dev/null | awk -v s=$S '$2==s{f=1} END{exit !f}'; }
move_all() { pactl list short sink-inputs 2>/dev/null | while read -r id rest; do pactl move-sink-input "$id" $S >/dev/null 2>&1; done; }
usb_card() { awk -F'[][]' '/USB-Audio/ {gsub(/ /, "", $2); print $2; exit}' "$CARDS" 2>/dev/null; }

# Moves each new sound the moment it starts. Restarts if the sound system does.
( while true; do
    pactl subscribe 2>/dev/null | while read -r l; do
      case "$l" in *"'new' on sink-input #"*) have_sink && pactl move-sink-input "${l##*#}" $S >/dev/null 2>&1 ;; esac
    done
    sleep 2
  done ) &
trap 'kill 0' EXIT

while true; do
  c=$(usb_card)
  if [ -n "$c" ] && ! have_sink; then
    sleep 1
    if pactl load-module module-alsa-sink device=hw:$c sink_name=$S sink_properties=device.description=USB_Audio >/dev/null 2>&1; then
      pactl set-sink-volume $S ${LIMIT}%
      pactl set-default-sink $S
      move_all
    fi
  elif [ -z "$c" ] && have_sink; then
    m=$(pactl list short modules 2>/dev/null | awk '/sink_name=usb_dac/ {print $1; exit}')
    [ -n "$m" ] && pactl unload-module "$m"
    pactl set-default-sink sink.primary_output 2>/dev/null
  fi
  sleep 2
done
