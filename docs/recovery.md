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
2. Choose **Add Sync** and select the original cloud folder. Vela finds its files and starts from the cloud. For a Vela-encrypted folder, choose the root containing `.vela.json`. Leave the objects inside it untouched.
3. Select an empty local folder. Choose **Two-Way** to continue syncing after the restore or **Download Only** to leave the cloud unchanged.
4. If prompted, enter the original folder password. Vela verifies the password and folder ID with [rclone crypt](https://rclone.org/crypt/) before presenting the plan. Review the download list, then click **Start Sync**. Vela establishes a new local baseline after the initial transfer passes verification.

The master password unlocks `accounts.conf` on this device. It cannot decrypt a folder. Vela clears in-memory passwords on quit. Unless you turn it off, the master password also stays in macOS Keychain so connections unlock at the next launch. Closing the window keeps the session active. If you choose to remember a folder password, Vela saves it in macOS Keychain after a successful sync. The task file stores only a reference. Keep a separate copy of the password for recovery on a new Mac or after removing the task. If you lose a folder password and have no export with its key, signing in to the provider cannot recover the encrypted data.

### What to preserve

Keep the original cloud root, including `.vela.json`. This small, readable marker contains the folder ID, format version and encryption mode. For encrypted folders, check its `Version` field before using standalone rclone.

| Version | Current files on the decrypted remote | Password verification | Cloud history |
| --- | --- | --- | --- |
| 2 | Remote root | Encrypted `Check` in the marker, bound to the ID and mode | Encrypted separately under the sibling `.vela-history/<ID>/` |
| 1 | `data/` | Encrypted `verify` file | `history/` on the same decrypted remote |

Vela keeps existing layouts in place. Always select the original root when reconnecting, even if it contains a folder named `data`. Older clients that only understand version 1 cannot open version 2. On S3, create new encrypted folders **inside** the bucket so the history stays in the same bucket.

- Unencrypted uploads and two-way syncs also use a marker. Download-only tasks do not write one.
- Vela uses the default salt. In `full` mode, names and contents are encrypted. In `files` mode, file names and contents are encrypted, but folder names stay visible. In `content` mode, names remain visible with a `.bin` suffix. To change modes, use **Edit Sync** with a new empty cloud folder. Keep the original password and check that your local copy is complete before switching.
- The local sync folder holds readable files. Allow space for temporary files, history and indexes. On macOS, `~/Library/Application Support/Vela/embedded` contains task metadata, including readable paths and timestamps. Protect your Mac account and consider disk encryption.

## Import an rclone crypt remote

Choose **Import Connections** and open the original `rclone.conf` containing both the `crypt` remote and its storage remote. Preserve the password, salt and filename settings. If the source configuration is encrypted, enter its password. Vela protects the local copy with the master password you set during setup on the new Mac.

In **Add Sync**, select the imported `crypt` remote and choose the folder as it appears through that remote. Use an empty local folder. Leave additional encryption off. Avoid syncing the underlying ciphertext as a second task.

Vela imports supported connections into a separate account store. It leaves the source configuration untouched. Keep the original configuration for unsupported backends and credentials that depend on external files or environment settings.

## Restore with standalone rclone

### Export before removing a task

In the desktop app, unlock the vault and open **Settings → rclone → Export Config…**. Choose a new file outside the sync folders. The encrypted export uses your current master password. Changing the master password in Settings leaves earlier exports encrypted with the password in use when you created them.

The export includes saved connections, credentials and imported `crypt` keys. To include keys for folders created in Vela, finish their first sync, unlock every encrypted folder, wait for active transfers to finish and select **Include keys for folders encrypted by Vela**. Each folder gets an additional `crypt` remote.

Keep the export and its password separately. Anyone with both can use the included credentials and keys. The export does not contain your files, local paths for sync tasks, schedules or sync history. Token updates stay with the application that refreshed them. Export again after changing credentials.

### Copy files to an empty destination

Quit Vela. Run these commands in the directory containing the exported configuration. When prompted, enter the master password you used at export time. Check the remote names before copying. This version 2 example assumes a Vela task called `Photos`, a configuration named `Vela-rclone.conf` and a new destination named `Photos-restored`.

```sh
rclone --config ./Vela-rclone.conf listremotes
rclone --config ./Vela-rclone.conf lsf "Vela-Photos:"
rclone --config ./Vela-rclone.conf copy "Vela-Photos:" ./Photos-restored
```

For **version 1**, use `Vela-Photos:data` in both commands. The default rclone settings may report skipping the unencrypted `.vela.json` marker. Investigate any other skipped objects. Check the restored files before changing the source.

Exported names can have substitutions or numeric suffixes. For imported `crypt` remotes and ordinary folders, use their original remote names and relative paths.

If you still know the folder password but did not export its key, you can create an rclone `crypt` remote over the original root containing `.vela.json`. Enter the original password, leave the salt blank and set filename encryption to `standard` for `full` mode or `off` for `content` mode. For `files`, use `filename_encryption = standard` and `directory_name_encryption = false`. Choose the source path by version as shown above.

## How desktop sync handles changes

| Mode | When an existing file changes | Files found on only one side |
| --- | --- | --- |
| Two-way | Compare both sides with the last successful sync. When both sides changed a file, keep both versions. The local one gets a new name, such as `notes (conflict 2026-12-14 093000).txt`, and both sync. | Copy new files to the other side. Move the other side's copy of a deleted file to history, then remove it. Keep a file deleted on one side but changed on the other. |
| Upload or download | Update from the source. Review overwrites of independently changed destination files. | Copy new source files and keep destination-only files. |
| Mirror | Update from the source with the same overwrite checks. | Copy new source files and move destination-only files to history. |

The first sync requires review, and so does a run that would remove more than half of the files on one side. Vela rescans after approval and asks again if the plan changes. A one-way run stops if the source is empty and the destination has files. Creating an encrypted folder requires at least one local file.

Before replacing or removing files, Vela records the operation, copies the previous version to history and verifies the copy. Plain folders use a sibling `.vela-history` directory. For version 2, Vela needs write access to the sibling history folder before it can replace or remove cloud files. If copying or verifying the previous version fails, Vela stops before changing that file. To read version 2 history with rclone, create a separate `crypt` remote pointing to the sibling `.vela-history/<ID>/` with the original password, salt and name settings. For version 1, use `Vela-Photos:history`. History is not pruned automatically. To recover an earlier version, pause sync and copy the version to a separate location for inspection.

Vela checks each upload and download as it runs. It hashes the bytes it sends or receives, the ciphertext for an encrypted folder, and compares the hash and size with what the cloud stores for that file. Nothing is read back. If the cloud stores no hash, only the size is compared. After the transfer, Vela rescans both sides and commits the new baseline only when just the planned files changed. Scans compare cloud files by the hash the cloud already stores, or by size and modification time, and local files by size and modification time, as rclone does. Scans never download content. When both sides changed a file to the same size, Vela reads both copies once to tell whether they match, which downloads the cloud copy.

## When a sync stops

- **Errors.** A scheduled folder retries on its own after an error, first after a minute and then at doubling intervals up to its schedule. Choose **Retry** to try sooner.
- **Interrupted transfer.** Completed writes remain in place. On restart, Vela pauses unfinished work. When you continue, Vela rescans both sides and plans from the files it finds. It removes leftover `.vela-part-*` files.
- **Missing or damaged marker.** Stop and verify the account, path and backups. Do not fabricate a marker or initialize a new folder over suspected ciphertext.
- **Removed task.** Removing a task leaves files and backups in place. If both folders now contain files, save the local copy separately and use an empty folder to reestablish two-way sync.

## Limits to plan for

Vela syncs regular files. It skips `.DS_Store` by default and does not reproduce empty directories, file permissions, macOS extended attributes or native Google Workspace documents. Vela skips symlinks, special files, unreadable folders, names that differ only in case, a file and a folder with the same name, names the cloud lists twice and names with line breaks or other control characters. Skipped items stay as they are on both sides, and **Sync Details** lists them. Keep credentials and configuration backups outside the sync tree.

Locks are local to one device. Two connections may point to the same storage. Other clients can change files between a scan and a write, so avoid concurrent writers and keep a separate backup.
