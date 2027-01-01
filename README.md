# Callback Command Center

> **This app does not bypass Commodore's blocking.** Callback Command Center does not remove or get around the Callback's app blocklist or its domain/content filtering of browsers and social media. It customizes the front screen, LEDs and audio, installs apps the phone already permits, and restores Sailfish's built-in navigation gestures.

One app for the Commodore Callback 8020. Connect once, then:

- **Screen:** change what sits behind the clock on the front screen. Use your own picture, fade or remove the circuit lines and unlit segments, pick any text color, and preview it the way the phone shows color. Load the phone's design back, undo, or revert to Commodore's original.
- **Lights:** dim, brighten or turn off the five notification LEDs. The level stays after a restart.
- **Touch:** bring back Sailfish's edge-swipe gestures on the home screen.
- **Audio:** send all sound to USB-C headphones or a USB DAC while one is plugged in, with a volume limit.
- **Apps:** drag and drop to install `.apk`, split sets (`.xapk` `.apks` `.apkm`), an `.apk` with its `.obb`, or Sailfish `.rpm`. List and remove installed apps, with an optional backup first.
- **Files:** a two-pane file manager. Copy, move, rename, view, edit and delete files on the phone and the computer, with optional root access to the whole phone.
- **Terminal:** a command line on the phone, as the normal user or as root. No separate SSH program needed.

It is one file. There is nothing to install, on the computer or the phone.

**[Download the latest version](https://github.com/darkuni/Callback-Command-Center/releases/latest)**

- `CallbackCommandCenter-windows-x64.exe` - Windows
- `CallbackCommandCenter-linux-x64` - Steam Deck / SteamOS and desktop Linux
- `CallbackCommandCenter-linux-arm64` - ARM Linux, such as the Steam Frame
- `CallbackCommandCenter-mac-universal.dmg` - Mac, macOS 11 or later. One app for both Apple silicon and Intel Macs.

**Updates.** When it starts, the app asks GitHub whether there is a newer release and shows a banner if there is. On Windows and Linux, **Update now** downloads the new version, checks it against GitHub's checksum, replaces the program in place and opens the new version in a new tab. Nothing updates unless you click it. On a Mac the banner links to the download instead. It only works from v1.3.2 on, so anyone on an older version has to download this one by hand.

This replaces the [Callback Front Screen Editor](https://github.com/darkuni/Callback-Front-Screen-Editor) and the [Callback Sideloader](https://github.com/darkuni/callback-sideloader). Both still work, and what they put on your phone carries over.

## Screenshots

### Screen - the front display
![Screen tab](https://raw.githubusercontent.com/darkuni/Callback-Command-Center/main/docs/screenshots/screen.png)

### Lights, Audio and Touch
![Lights tab](https://raw.githubusercontent.com/darkuni/Callback-Command-Center/main/docs/screenshots/lights.png)
![Audio tab](https://raw.githubusercontent.com/darkuni/Callback-Command-Center/main/docs/screenshots/audio.png)
![Touch tab](https://raw.githubusercontent.com/darkuni/Callback-Command-Center/main/docs/screenshots/touch.png)

### Apps
![Apps tab](https://raw.githubusercontent.com/darkuni/Callback-Command-Center/main/docs/screenshots/apps.png)

### Files
![Files tab](https://raw.githubusercontent.com/darkuni/Callback-Command-Center/main/docs/screenshots/files.png)

### Terminal
![Terminal tab](https://raw.githubusercontent.com/darkuni/Callback-Command-Center/main/docs/screenshots/terminal.png)

## Read this first

**Use this at your own risk.** This is an unofficial tool, provided as is, with no warranty of any kind. You are responsible for what you do with your phone.

- **It could stop working at any time.** It depends on how the phone's software works today, and Commodore or Jolla can change that without notice.
- **An OS update or factory reset will remove your changes.** Expect to send your screen design again afterward, and keep copies of your picture and of the apps you install.
- **Developer mode is required.** It turns on remote access (SSH) to your phone. Use a strong password, only connect on a network you trust, and turn remote connection back off when you are done. Your changes stay.

## Set up the phone (once)

1. Open **Settings > Developer tools**.
2. Turn on **Developer mode** and accept the warning. The phone may need to be online to finish.
3. Turn on **Remote connection**. This enables SSH.
4. Set a password and save it.
5. To install apps, also turn on **Allow untrusted software**.

## Use it

1. Run the app. It opens in your web browser.
   - **Windows:** double-click the `.exe`. Windows may warn that the publisher is unknown, because the app is not signed.
   - **Mac:** see [Mac: first run](#mac-first-run).
   - **Linux and Steam Deck (Desktop Mode):** right-click the file, choose Properties > Permissions, allow it to run, then double-click it.
2. Connect the phone one of two ways:
   - **USB cable:** plug it in and pick **Developer mode** on the phone's USB prompt. The address is `192.168.2.15`.
   - **Wi-Fi:** put the phone and computer on the same network and use the address shown in Developer tools.
   - **On a Mac, use Wi-Fi.** macOS does not bring up the Callback's USB network connection the way Windows and Linux do, so `192.168.2.15` cannot be reached over the cable.
3. Type the address and password, press **Connect**, and use the tabs.
4. Optional: tick **Save the address and password on this computer** before you connect, and next time you only press **Connect**.

**About saving the password.** It gives full control of your phone, including root, so do not save it on a shared computer. On Windows it is encrypted for your Windows account. **On Linux, Steam Deck and Mac it is not encrypted**: it sits in a settings file that only your user account can read. Anyone who can use your account can connect with it. Untick the box to delete it.

### The Files tab

It opens with the computer on the left and the phone on the right, but either pane can show either one. The row of small buttons jumps to common folders, the SD card and drives.

- **Copy and move:** select files and press the button, or drag them to the other pane (hold Shift to move). You can also drop files and folders in from your desktop. If something is already there you choose to skip, keep both or replace.
- **Keys:** F2 rename, F3 view, F4 edit, F5 copy, F6 move, F7 new folder, F8 or Delete to delete. Tab switches panes, Backspace goes up, and typing jumps to a name.
- **Hidden files and folders:** tick **Show hidden files and folders**, or press Ctrl+H.
- **View and edit:** double-click a picture or a text file. Edits keep the file's owner, permissions and line endings.
- **Delete is permanent.** It asks first, but nothing goes to a trash or recycle bin, on either side.
- **Root access** is off until you tick it. It then opens every folder on the phone, and system folders ask again before anything in them changes. **Changing or deleting the wrong system file can leave the phone unable to start.** It switches off when you reconnect or close the app.

### The Terminal tab

It opens a shell on the phone as the normal user. **New root shell** signs in through `devel-su` with the password you connected with, so there is nothing more to type. In the Files tab, **Terminal here** opens one in the folder you are looking at. Ctrl+C copies when text is selected and stops the running command when none is. Avoid Ctrl+W, which the browser uses to close the tab.

**Script buttons** sit above the terminal and work like the presets on a car radio. Click one (or press Alt+1 to Alt+9) to run it in the open shell, and hold it or right-click it to change its name, script or place, or delete it. **+** adds your own. A few harmless examples are there to start with. They are saved with the app's settings as plain text, so do not put passwords in them.

**There are no guard rails here.** Commands run exactly as you type them, and a wrong one as root can leave the phone unable to start.

When you are done, press **Quit** at the top right, or just close the browser tab. The app shuts down a few seconds later.

### Mac: first run

macOS asks for two approvals the first time, because the app is not signed with an Apple certificate.

1. Open the `.dmg`, drag the app to Applications, and open it from there. macOS blocks it.
2. Go to **System Settings > Privacy & Security**, scroll down, and choose **Open Anyway**.
3. When you connect to the phone, macOS asks to let the app find devices on your local network. Choose **Allow**.

If it still cannot reach the phone, open **System Settings > Privacy & Security > Local Network** and turn the app on. Then quit the app and open it again.

If you closed the page by accident, click the app in the Dock to bring it back.

## What it does to the phone

**Screen, Lights, Touch and Audio** do not use root or change any system files.

- **Screen** copies the front screen's files into `~/.local/share/callback-front`, edits that copy, and changes one user setting to point at it: `/desktop/lipstick-jolla-home/aux_display_view`. To undo it by hand, log in over SSH as `defaultuser` and run `dconf reset /desktop/lipstick-jolla-home/aux_display_view`. After an OS update, send your design again so it is rebuilt from the phone's new files; the app tells you when it is out of date, and stops without changing anything if the new files are too different to edit safely.
- **Lights** writes the level to `/sys/class/leds/aw91xxx_led/brightness`, which the normal user may change. To keep it after a restart, it adds `~/.config/systemd/user/callback-front-leds.service`. **Back to Commodore's level** puts the old level back and removes that job.
- **Touch** sets one user setting, `/desktop/sailfish/touch_input/apps/lipstick-jolla`, to `true`. Commodore ships it as `false`, which also turns off the edge swipes. **Back to Commodore's setting** resets it.
- **Audio** adds `~/.config/systemd/user/callback-front-usb-audio.service`, which runs `~/.local/share/callback-front/usb-audio.sh`. While a USB audio device is plugged in, it tells the sound system about it and moves every sound there. **Turn off** removes both files. Phone calls are heard in the headphones too.

**Apps** uses the developer password to act as root, the same way you would by hand with `devel-su`:

- APKs install through Sailfish's `apkd-install`. Split sets go through an Android `pm install` session inside AppSupport. OBB files go to `android_storage/Android/obb/<package>/`.
- RPMs install with `pkcon install-local`.
- Removing lists only apps you added (Android apps from outside the system, and Sailfish `harbour-` and `openrepos-` packages), so core parts of the phone cannot be removed by accident. **Back up first** copies an Android app's APK and OBB files to a `CallbackCommandCenter-backups` folder next to the app (in Documents on a Mac) before removing it.

**Files** leaves nothing on the phone besides the files you put there. It works over the same SSH connection. With root access on, each action runs through `devel-su` with the developer password. A copied file arrives under a temporary name (`.ccc-part-...`) and only takes its real name once it is complete, so a pulled cable never leaves half a file in place of a good one. What root puts in your own folders still belongs to you.

Your password is kept in memory only, unless you choose to save it. A saved one goes in `settings.json` in the app's settings folder (`%AppData%\callback-command-center` on Windows, `~/.config/callback-command-center` on Linux, `~/Library/Application Support/callback-command-center` on a Mac), and is only used for the address and user it was saved for. The app remembers each phone's SSH fingerprint and warns you if it changes.

## Build

    ./build.sh       # Windows and Linux, from any machine
    ./build-mac.sh   # the Mac app, on a Mac with Xcode's command line tools

Dependencies are vendored, so it builds offline. Needs Go 1.24 or later.

## License

[MIT](LICENSE). The app also includes Go's SSH library, which has its own [BSD license](vendor/golang.org/x/crypto/LICENSE), and [xterm.js](https://xtermjs.org), which has its own [MIT license](web/xterm/LICENSE).

Commodore's and Jolla's screen files are proprietary and are not included here. The clock font, VFD Nova, is marked public domain by its [source](https://www.fontspace.com/vfd-nova-font-f99475).

This is an unofficial project. It is not made or endorsed by Commodore or Jolla.