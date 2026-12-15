# Recover files and move to a new Mac

[Back to Vela](../README.md) · **English** · [简体中文](recovery.zh-Hans.md)

First identify how the cloud folder was created. Leave the original files in place, stop other clients that write to this folder and choose an **empty local folder** for the restore. Keep an independent backup until you have opened and checked the restored files.

| What you have | Where to start |
| --- | --- |
| A folder encrypted by Vela | [Reconnect the original cloud folder](#reconnect-a-vela-folder) using the original folder password. |
| A `crypt` remote set up in rclone | [Import the existing configuration](#import-an-rclone-crypt-remote) with its underlying storage remote. |
| A folder of ordinary files | [Link the existing folder](#reconnect-a-vela-folder) without enabling encryption. |
| An export and no Vela installation | [Restore with standalone rclone](#restore-with-standalone-rclone). |

## Reconnect a Vela folder

1. Sign in to the same cloud account on the new Mac, select the same drive or reconnect the same S3 endpoint and bucket. You can also import your existing rclone configuration.
2. Choose **Add Sync** and select the original cloud folder. Vela finds its files. For a Vela-encrypted folder, choose the root containing `.vela.json`. Leave the objects inside it untouched.
3. Select a local folder. An empty one receives every file. One that already has files merges with the cloud, and a file that differs keeps both versions. Choose **Two-Way** to continue syncing after the restore or **Download Only** to leave the cloud unchanged.
4. If prompted, enter the original folder password. Vela opens the folder with [rclone crypt](https://rclone.org/crypt/) and decrypts its copy of `.vela.json`. A wrong password stops here, before any transfer. Vela establishes a new local baseline after the initial transfer and a rescan match the plan.

The master password unlocks `accounts.conf` on this device. It cannot decrypt a folder. Vela clears in-memory passwords on quit. Unless you turn it off, the master password also stays in macOS Keychain or Windows Credential Manager so connections unlock at the next launch. Closing the window keeps the session active. If you choose to remember a folder password, Vela saves it in `accounts.conf` after a successful sync, so it unlocks together with your connections. The task file stores only a reference. If you lose the master password, you also lose the remembered folder passwords. Keep a separate copy of the password for recovery on a new computer or after removing the task. If you lose a folder password and have no export with its key, signing in to the provider cannot recover the encrypted data.

### What to preserve

Keep the original cloud root, including `.vela.json`. This small, readable marker holds the folder ID and encryption mode. An encrypted folder uses rclone's standard `crypt` layout, so a stock `rclone` `crypt` remote with the same password, salt and name settings reads it. The folder also holds an encrypted copy of `.vela.json`. Vela checks the password by decrypting that copy and comparing it with the readable marker.

This example shows a cloud folder `Backups/Photos` and the history beside it.

```text
Backups/
  Photos/
    .vela.json          readable marker with the folder ID and mode
    ...                 synced files, encrypted by rclone crypt if you chose encryption
  .vela-history/
    <ID>/               history of an encrypted folder, encrypted with the same key
    <16 hex digits>/    history of an unencrypted folder, one ID per folder path
```

Always select the original root when reconnecting. On S3, create new encrypted folders **inside** the bucket so the history stays in the same bucket.

- Unencrypted uploads and two-way syncs also use a marker. Download-only tasks do not write one.
- Vela uses rclone's default salt. In `full` mode, names and contents are encrypted. In `files` mode, file names and contents are encrypted, but folder names stay visible. In `content` mode, names remain visible with a `.bin` suffix. To change modes, use **Edit Sync** with a new empty cloud folder. Keep the original password and check that your local copy is complete before switching.
- The local sync folder holds readable files. Allow space for temporary files, history and indexes. On macOS, `~/Library/Application Support/Vela/embedded` contains task metadata, including readable paths and timestamps. Protect your Mac account and consider disk encryption.

## Import an rclone crypt remote

Choose **Import Connections** and open the original `rclone.conf` containing both the `crypt` remote and its storage remote. Preserve the password, salt and filename settings. If the source configuration is encrypted, enter its password. Vela protects the local copy with the master password you set during setup on the new Mac.

In **Add Sync**, select the imported `crypt` remote and choose the folder as it appears through that remote. Leave additional encryption off. Avoid syncing the underlying ciphertext as a second task.

Vela imports supported connections into a separate account store. It leaves the source configuration untouched. Keep the original configuration for unsupported backends and credentials that depend on external files or environment settings.

## Restore with standalone rclone

### Export before removing a task

In the desktop app, unlock the vault and open **Settings → rclone → Export Config…**. Choose a new file outside the sync folders. The encrypted export uses your current master password. Changing the master password in Settings leaves earlier exports encrypted with the password in use when you created them.

The export includes saved connections, credentials and imported `crypt` keys. To include keys for folders created in Vela, finish their first sync, unlock every encrypted folder, wait for active transfers to finish and select **Include keys for folders encrypted by Vela**. Each folder gets an additional `crypt` remote.

Keep the export and its password separately. Anyone with both can use the included credentials and keys. The export does not contain your files, local paths for sync tasks, schedules or sync history. Token updates stay with the application that refreshed them. Export again after changing credentials.

### Copy files to an empty destination

Quit Vela. Run these commands in the directory containing the exported configuration. When prompted, enter the master password you used at export time. Check the remote names before copying. This example assumes a Vela task called `Photos`, a configuration named `Vela-rclone.conf` and a new destination named `Photos-restored`.

```sh
rclone --config ./Vela-rclone.conf listremotes
rclone --config ./Vela-rclone.conf lsf "Vela-Photos:"
rclone --config ./Vela-rclone.conf copy "Vela-Photos:" ./Photos-restored
```

rclone may report that it skips the readable `.vela.json` marker, because its name is not encrypted. The restored folder gets the decrypted copy of `.vela.json`, which you can delete. Investigate any other skipped objects. Check the restored files before changing the source.

Exported names can have substitutions or numeric suffixes. For imported `crypt` remotes and ordinary folders, use their original remote names and relative paths.

### Recreate the key from the folder password

If you still know the folder password but did not export its key, add a `crypt` remote over the original root containing `.vela.json`. Get the `password` value from `rclone obscure 'your folder password'`. Leave out `password2`, because Vela uses rclone's default salt. This example uses a storage remote named `mydrive` and a folder in `full` mode.

```ini
[Photos-crypt]
type = crypt
remote = mydrive:Backups/Photos
password = <output of rclone obscure>
filename_encryption = standard
```

For `files` mode, add `directory_name_encryption = false`. For `content` mode, use `filename_encryption = off` instead. Copy from `Photos-crypt:` as shown above.

## How desktop sync handles changes

| Mode | When an existing file changes | Files found on only one side |
| --- | --- | --- |
| Two-way | Compare both sides with the last successful sync. The first sync has none, so it treats every file as new on its side, as `rclone bisync --resync` does. When both sides changed a file, keep both versions. The local one gets a new name, such as `notes (conflict 2026-12-14 093000).txt`, and both sync. | Copy new files to the other side. Move the other side's copy of a deleted file to history, then remove it. Keep a file deleted on one side but changed on the other. |
| Upload or download | Update from the source. Review overwrites of independently changed destination files. | Copy new source files and keep destination-only files. |
| Mirror | Update from the source with the same overwrite checks. | Copy new source files and move destination-only files to history. |

A run that would remove more than half of the files on one side waits for review. So does a one-way run that would overwrite a destination file, including a first one. A first two-way sync removes nothing and starts without review. Vela rescans after approval and asks again if the plan changes. A one-way run stops if the source is empty and the destination has files. Creating an encrypted folder requires at least one local file.

Vela records the planned operations, then applies them the way `rclone bisync` applies a batch. Uploads run as one `rclone copy` of exactly the planned files, and downloads run as another. Removals follow. Each copy runs rclone's default 4 transfers and 8 checkers. rclone checks each copied file by its size and a hash both sides support. If the cloud stores no hash, rclone compares only the size.

Every file that a run replaces or removes moves to the run's history first, as with rclone's `--backup-dir`. On the cloud, the old version moves on the server where the backend supports it. If Vela cannot write the history folder, it stops before it changes the file.

- **Local history.** `.vela-history/<task ID>/<run>/` beside the local folder. Only your Mac account can open it.
- **Cloud history.** `.vela-history/` beside the cloud folder, as shown in [What to preserve](#what-to-preserve). Each run gets its own folder, named by date, time and a random suffix.

To read the history of an encrypted folder with rclone, create a separate `crypt` remote with the same settings, and point `remote` at `.vela-history/<ID>` beside the folder. History is not pruned automatically. To recover an earlier version, pause sync and copy the version to a separate location for inspection.

A destination file can change after Vela makes its plan. The run still replaces it with the file from the other side, and the changed file moves to history. Downloads land in `.vela-staging/<task ID>/` beside the local folder, on the same disk, and then move into place with `--backup-dir`, as `rclone move` does. If you save a file while Vela downloads a new version of it, your saved version goes to history. Only a save in the instant of the final rename can be overwritten.

Scans compare each file by its size and one hash that the backend stores, as `rclone --checksum` does. Each backend uses one hash type, such as SHA-256, the Dropbox content hash, MD5, SHA-1 or the OneDrive QuickXorHash. For an encrypted folder, Vela compares the hash of the ciphertext, as `rclone cryptcheck` does. Where the backend stores no hash, as on this Mac's disk, scans compare size and modification time. Scans never download content. When both sides hold different records of a file at the same size, as after both changed it or on a first sync, Vela reads both copies once to tell whether they match, which downloads the cloud copy. After the transfers, Vela rescans both sides and commits the new baseline only when just the planned files changed.

## When a sync stops

- **Errors.** A scheduled folder retries on its own after an error, first after a minute and then at doubling intervals up to its schedule. Choose **Retry** to try sooner.
- **Interrupted transfer.** Completed writes remain in place. On restart, Vela pauses unfinished work. When you continue, Vela rescans both sides and plans from the files it finds. It deletes the leftover `.vela-staging` folder and downloads those files again.
- **Missing or damaged marker.** Stop and verify the account, path and backups. Do not fabricate a marker or initialize a new folder over suspected ciphertext.
- **Removed task.** Removing a task leaves files and backups in place. Adding the same folders again merges them as a first sync does.

## Limits to plan for

Vela syncs regular files. It never syncs system files or Office temporary files, such as `.DS_Store`, `Thumbs.db` and `~$` lock files, and does not reproduce empty directories, file permissions, macOS extended attributes or native Google Workspace documents. Vela skips symlinks, special files, unreadable folders, names that differ only in case, a file and a folder with the same name, names the cloud lists twice and names with line breaks or other control characters. Skipped items stay as they are on both sides, and **Sync Details** lists them. Keep credentials and configuration backups outside the sync tree.

Locks are local to one device. Two connections may point to the same storage. Other clients can change files between a scan and a write, so avoid concurrent writers and keep a separate backup.
