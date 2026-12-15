<h1 align="center">
  <img src="internal/app/assets/vela.svg" width="56" alt="">
  <br>Vela
</h1>

<p align="center">Sync folders between your Mac and the cloud. Keep local files readable and encrypt the cloud copy if you choose.</p>

<p align="center"><strong>English</strong> · <a href="docs/README.zh-Hans.md">简体中文</a> · <a href="docs/README.zh-Hant.md">繁體中文</a> · <a href="docs/README.ja.md">日本語</a> · <a href="docs/README.ko.md">한국어</a></p>

![Vela on macOS showing a two-way sync in progress and two completed transfers](docs/images/vela-en.png)

Vela is a native [MyGo](https://mygo.run/) app with [rclone](https://rclone.org/) built in. Connect Google Drive, OneDrive, Dropbox, Amazon S3, an S3-compatible service or a WebDAV server. Each folder has its own direction, schedule and encryption settings.

**Developer preview · macOS first · [MIT](LICENSE)**

For Apple Silicon, download the DMG and its `.sha256` file from [Releases](https://github.com/UNICKCHENG/Vela/releases) when available. In the download folder, run `shasum -a 256 -c Vela-0.2.2-macOS-arm64.dmg.sha256` with the actual checksum filename. The app is ad hoc signed and has not been notarized by Apple.

Vela checks for stable releases daily. Open **Settings → Check for Updates** to check now or turn off automatic checks. Vela verifies the DMG against GitHub’s SHA-256 digest before you open it. Let sync finish, quit Vela, then drag the new app to Applications and replace the old copy.

On Windows, download `Vela-0.2.2-Windows-x64.exe` for an Intel or AMD PC, or `Vela-0.2.2-Windows-arm64.exe` for an Arm PC such as a Snapdragon laptop, with the current version, and run it. The executable is unsigned, so SmartScreen may warn the first time. Updates install inside the app. Once the download passes verification, **Restart to Update** replaces Vela.exe and reopens Vela. Keep Vela.exe in a folder you can write to, such as one in your user folder.

## Try it without a cloud account

On a Mac with Go 1.27.5 and the Xcode Command Line Tools, run this from the repository root. Vela builds from source. You don't need to install rclone to run it.

```sh
make try
```

1. Click **Local Test ↗** to open the temporary workspace in Finder.
2. Choose **Add Sync**. Keep the defaults, select **Review Changes**, then **Start Sync**. Look for `Hello.txt` in `Cloud/Demo`.
3. Create a file in `Cloud/Demo` and run the sync again. It should appear in `Local`.

Each test session starts fresh. Press **⌘Q** to quit test mode and run `open -n build/Vela.app` to connect a real account. To build a drag-and-drop installer, run `make dmg`. The disk image in `build/` is for the Mac's current architecture.

## Connect storage

At first launch, Vela uses your Mac’s language if it supports it, otherwise English. You can change it in **Settings**. Set a master password of at least 12 characters. It unlocks all saved connections on this Mac. To change it, open **Settings → Master password → Change Password**.

Click **+** next to **Cloud storage** to add a connection.

| Service | What to provide |
| --- | --- |
| Google Drive | Enter the client ID and secret of [your own desktop OAuth client](https://rclone.org/drive/#making-your-own-client-id), then sign in through your browser for My Drive. rclone is retiring its shared client, so new connections require your own. For a shared drive, import a configured remote. |
| OneDrive or Dropbox | Sign in through your browser. If OneDrive lists several drives, choose the one you want. |
| Amazon S3 or S3-compatible storage | Enter the region and access keys. For other S3 providers, also enter the HTTPS endpoint. Choose a path such as `my-bucket/photos` when adding the folder. |
| WebDAV | Enter the server URL, username and password, such as `https://cloud.example.com/remote.php/dav/files/alice` for Nextcloud. Vela accepts `http://` only for a server on your local network. Choose the service type your server runs. With **Other**, Vela compares files by size and modification time. |
| Existing rclone configuration | Choose **Import Connections**, open `rclone.conf` and review the supported remotes. Include the underlying remote for `crypt`. Vela works on its own copy. |

New Google Drive connections default to **Limited access** (`drive.file`). Only files created by or shared with the same app are visible. If an existing folder or some of its files are missing, **Full access** (`drive`) lets Vela manage all files in Drive. Google may show an unverified app warning for this permission. Imported rclone connections keep their original permissions.

## Choose where to start

Press **⌘N** to add a sync and choose a folder on your Mac and a cloud folder. Two-way sync keeps the two folders the same. Its first run merges them, as `rclone bisync --resync` does. It copies files found on one side, skips identical ones and keeps both versions of a file that differs. It removes nothing. One folder can also sync to several clouds, such as Google Drive and S3, when each of those syncs is two-way or upload only.

- **Files on your Mac.** Choose an empty or new cloud folder to encrypt it. Encrypt file contents only, include file names, or include both file and folder names.
- **Files in the cloud.** Choose the original cloud folder and a local folder. If Vela encrypted it, enter the original folder password. If you imported a `crypt` remote, select it directly and leave additional encryption off.

When the same file changes on both sides, two-way sync keeps both versions. It renames your local copy, for example to `notes (conflict 2026-12-14 093000).txt`, and syncs both files. One-way sync keeps files found only at the destination unless you enable mirroring, which moves those files to history. Vela asks you to review a run that would remove more than half of the files on one side.

> [!IMPORTANT]
> Your master password unlocks saved connections. A separate folder password decrypts your files. Keep that password and an independent backup. Run only one writer against a cloud folder at a time.

## Day to day

- Closing the window keeps sync running. Click the menu bar icon to check progress or open a folder’s sync details. Click outside to dismiss the panel. Press **⌘Q** to quit Vela. Vela remembers the master password in macOS Keychain (Windows Credential Manager on Windows) by default, so scheduled syncs resume after a restart without asking. Turn this off in **Settings** to enter it at each launch. You can opt to remember folder passwords. Vela keeps them in the account store encrypted with your master password, so those folders unlock with your connections. If you lose the master password, you also lose the remembered folder passwords.
- Open **Sync Details → Edit Sync** to change folders, direction, schedule or exclusions. System files and Office temporary files, such as `.DS_Store`, `Thumbs.db` and `~$` lock files, are never synced. To change encryption, select a new empty cloud folder. Review the plan before syncing. The previous folder stays intact.
- Automatic sync checks each folder every five minutes while Vela is open and unlocked. You can set a custom interval of one minute or more, run manually or run once.
- Press **⌘K** to search the last successful local file index.
- Vela connects through the proxy in your Mac’s network settings. To connect directly or use another proxy, open **Settings → Proxy** and enter an address such as `127.0.0.1:7890` or `socks5://127.0.0.1:1080`. A password in the address is kept in Keychain or Windows Credential Manager. A change applies from the next connection. A sync in progress keeps its connection.
- To use rclone independently, choose **Settings → rclone → Export Config…**. To include Vela folder keys, complete the first sync, unlock the folders and select the key option. Store the encrypted configuration outside synced folders. Your files are at the root of the exported `crypt` remote. [Recover files with or without Vela](docs/recovery.md).

## Platform support

Vela currently ships for Apple Silicon Macs.

See [Contributing](CONTRIBUTING.md) for build targets, tests and translation guidance. Vela is available under the [MIT License](LICENSE). [Third-party notices](docs/NOTICE.txt) apply to the bundled components.
