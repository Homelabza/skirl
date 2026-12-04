# Backup and restore

One command copies everything Skirl knows into one file, while the server keeps running. Keep that file somewhere other than the server. To go back to it, stop the server and restore it.

## Making a backup

On a machine with the program installed:

```sh
skirl backup --with-attachments /var/backups/skirl-2026-12-01.tar.gz
```

```text
Backed up the database (schema 36) and 3 attachment files to /var/backups/skirl-2026-12-01.tar.gz.
It holds every message, the password hashes, the hashed tokens and the push keys: keep it as safe as the data directory.
```

Without `--with-attachments` it copies only the database, into a file of its own (name it `.db`). The copy is right even while messages arrive: the database is copied in one go, before the files. The backup is readable only by the user who made it, and a file that exists already is never overwritten: give each backup a new name.

### In Docker

The image has no shell, so this takes three steps: make the backup inside the container's volume, copy it out to the folder you are in, then remove it from the volume.

<!-- path: docker-backup -->
<!-- run -->
```sh
docker exec skirl /skirl backup --data-dir /data --with-attachments /data/skirl-backup.tar.gz
```

<!-- run -->
```sh
docker cp skirl:/data/skirl-backup.tar.gz ./skirl-2026-12-01.tar.gz
```

<!-- run -->
```sh
docker run --rm --volumes-from skirl busybox:1.37 rm /data/skirl-backup.tar.gz
```
<!-- /path -->

The last one starts a tiny container that only deletes that file. These work the same for a container started with Docker Compose by the install guide, which is also called `skirl`.

### With systemd

Run it as the service's user. Once, make a folder that user may write to:

```sh
sudo install -d -o skirl -g skirl -m 0700 /var/backups/skirl
```

Then:

```sh
sudo -u skirl skirl backup --data-dir /var/lib/skirl --with-attachments /var/backups/skirl/skirl-2026-12-01.tar.gz
```

### Every night

With the systemd service, a file `/etc/cron.d/skirl-backup` holding this line makes one at a quarter past three every night, named by the date:

```cron
15 3 * * * skirl /usr/local/bin/skirl backup --data-dir /var/lib/skirl --with-attachments /var/backups/skirl/skirl-$(date +\%F).tar.gz
```

Each night adds a file: remove old ones yourself, and copy them off the machine. In Docker, put the three commands above in a script and run that from cron instead.

## What a backup holds

- **The whole database**: people and their roles, tokens, topics and who may use them, the messages the topics still keep with what each person has read, the phones and browsers that get notifications, the delivery log, your templates, every setting, and the server's **push keys**. Everything in it, one by one: [In the database](privacy.md#in-the-database).
- **With `--with-attachments`**, also the files people sent with messages.

A backup is as sensitive as the server itself: whoever has it can read every message the topics still keep, private ones included. It holds passwords and tokens only as hashes, never as they were typed; still, anyone who has the backup could try to guess weak passwords from their hashes. The private push key is in the database in clear, so with the backup they could send notifications to the phones and browsers in it, as Skirl, until the key is replaced: if a backup may have got out, replace the push keys ([Replacing the push keys](diagnostics.md#replacing-the-push-keys)). It also holds any webhook bodies a topic caught while someone was [listening for a real message](listen.md), and those can hold secrets. Keep it where only you can read it, as you would the server itself.

### Without the attachments

A backup of only the database brings back everything but the files. Their messages still show the file's name, and opening the file answers "page not found". Files are kept only for a while anyway ([Keep files for](admin-settings.md#keep-files-for), a week unless changed), so such a backup loses at most the files of that last stretch.

It does not hold the files' links either: the database keeps only a fingerprint of each file's address (`/file/…`), not the address, so the backup cannot be used to download the files from the server. The addresses are the files' names in the `attachments` folder, so a backup with `--with-attachments` holds both.

### What a backup taken before a delete holds

A backup is the database as it was when it was made. A message deleted (or expired) afterwards is still in it, words and all, and a restore brings it back. A backup made after the delete does not hold it: the deleted message, its words in the search index, and a forgotten capture are overwritten in the database file when they are deleted, not only hidden.

That includes the copies Skirl takes before each upgrade (`backups/` in the data directory): each holds what was there at that upgrade. Delete them once the upgrade is settled if they hold something that must go ([Going back](upgrading.md#going-back)).

### Without a backup

If the data directory is lost and there is no backup, everything in it is gone: people, topics, messages and settings. A new server makes new push keys, so every phone and browser has to turn notifications on again.

## Restoring

The server must be stopped: restore refuses while one is using the data directory ("stop the server before restoring"). It puts the backup into an empty data directory; for one that has data, add `--force`, and it replaces the database, and from an archive the files too.

Before it touches anything, it checks that the backup holds what skirl backup writes and nothing else:

- the database is sound (SQLite's own check, the search index included), and from this version of Skirl or an older one;
- its tables, indexes, triggers and views are exactly the ones Skirl's own updates make for that version, made the same way, so a backup someone has changed cannot bring in a trigger or view of theirs that the server would run;
- in an archive: the database first, then only the files the database knows, each of the size it records, and the small description skirl backup adds last. A file the database does not know (one sent while the backup was being made) is left out, as the server would remove it, and the command says how many. Every part's size is checked before it is written: no file larger than the database says, and (on Linux, macOS and FreeBSD) nothing that would leave less than 64 MB free on the disk, so a small file cannot fill it.

Anything else (another trigger, an extra file, a folder, a link, data after the end) is refused, and nothing is changed.

```text
Restored the database and 3 attachment files (schema 36) into /var/lib/skirl. Start the server on it: skirl serve --data-dir /var/lib/skirl
```

### Restoring in Docker

Stop the container; its volume stays:

<!-- path: docker-restore -->
<!-- run -->
```sh
docker stop skirl
```

On Linux, the container's user (number 65532) must be able to read the backup. Give it the file:

<!-- run -->
```sh
sudo chown 65532:65532 skirl-2026-12-01.tar.gz
```

Then, in the folder that holds the backup, restore it into the stopped container's volume with a one-off container, and start Skirl again. The command hands the container the file alone, not the folder, so it works in a folder only you may open, such as your home folder on Ubuntu:

<!-- run -->
```sh
docker run --rm --volumes-from skirl --entrypoint /skirl -v "$PWD/skirl-2026-12-01.tar.gz":/restore/skirl-2026-12-01.tar.gz:ro ghcr.io/homelabza/skirl:1.0.0-rc.7 restore --force --data-dir /data /restore/skirl-2026-12-01.tar.gz
```

<!-- run -->
```sh
docker start skirl
```
<!-- /path -->

Skirl's tests follow these steps, and the backup steps in Docker above, on Linux as written.

### Restoring with systemd

```sh
sudo systemctl stop skirl
```

```sh
sudo -u skirl skirl restore --force --data-dir /var/lib/skirl /var/backups/skirl/skirl-2026-12-01.tar.gz
```

```sh
sudo systemctl start skirl
```

The service's user must be able to read the backup: one it made itself, it can. Give it one that came from elsewhere:

```sh
sudo chown skirl:skirl /var/backups/skirl/skirl-2026-12-01.tar.gz
```

### A backup from another version

A backup from an older Skirl is fine: the server brings it up to date when it starts, after copying it ([What happens to the database](upgrading.md#what-happens-to-the-database)). One from a newer Skirl is refused ("a newer release of skirl has used it"): restore it with that version or a newer one.

The copies Skirl makes by itself before each upgrade (in `backups/` in the data directory) are backups of the database too, and restore the same way: [Going back](upgrading.md#going-back).

## Moving to another machine

1. On the new machine, install Skirl with the [install guide](../install.md) up to the step that starts it. Do not create an admin there: everything comes from the backup.
2. On the old machine, make a backup with `--with-attachments`, and stop the old server straight after: what arrives there after the backup would be lost.
3. Copy the backup to the new machine, restore it there with `--force` as above, and start Skirl.
4. Point the server's name (`notify.example.com`) at the new machine.

Keep the same address. Everything people have points at it: the app on their Home Screen, links in old notifications, and every script and tool that sends. The address, the people and every setting come with the backup; what you set in `.env` or the service (such as `SKIRL_BASE_URL`) does not, so set it again on the new machine.

## Checking a backup

To see that a backup is sound without touching the server, restore it into a new, empty folder: that runs the same checks, then shows what is in it.

```sh
skirl restore --data-dir /tmp/skirl-check /var/backups/skirl-2026-12-01.tar.gz
```

```sh
skirl user list --data-dir /tmp/skirl-check
```

Then delete that folder. Do not start a server on it while the real one runs: it has the same push keys and devices, so it would send scheduled messages to the same phones too.

In Docker, the same check in a one-off container, from the folder that holds the backup (on Linux, after giving it to 65532 as for restoring); the copy goes with the container:

<!-- path: docker-restore -->
<!-- run -->
```sh
docker run --rm --entrypoint /skirl -v "$PWD/skirl-2026-12-01.tar.gz":/restore/skirl-2026-12-01.tar.gz:ro ghcr.io/homelabza/skirl:1.0.0-rc.7 restore --data-dir /tmp/skirl-check /restore/skirl-2026-12-01.tar.gz
```
<!-- /path -->

A damaged file is refused with what is wrong, such as "is neither a Skirl database nor a skirl backup archive" or "failed SQLite's integrity check". One that was changed is refused with what it holds that Skirl's own backup would not: "is not a database Skirl made: its schema is not the one Skirl's migrations make at version 36: it has trigger …", or "refusing it, not a backup skirl made: the entry … is not part of a skirl backup".

skirl backup checks the copy it makes the same way. When the database has something Skirl did not make (an index someone added by hand, say), it still writes the backup but warns: "skirl restore will refuse this backup: …". Remove what was added from the database, or keep an older backup that restores.

## The data directory

Everything Skirl keeps is in one folder, its data directory: `/data` in the Docker image (the container's volume), `/var/lib/skirl` with the systemd service, and `./data` in the folder skirl serve was started in otherwise. What each file in it holds: [The data directory](privacy.md#the-data-directory).

On Linux, macOS and in the Docker image, the folder and everything in it are readable by the user Skirl runs as and nobody else but root (folders `0700`, files `0600`). Skirl makes them that way and, at each start of the server or of a command, puts right what it finds open to others (a folder made by hand, an older install): the log says what it changed. If it cannot (the folder belongs to another user, as a bind mount made by root may), the log says so as an error and **Admin → Diagnostics** warns on the database check ([The database is writable](diagnostics.md#the-database-is-writable)). Then make the folder belong to the user Skirl runs as, 65532 in the image; for a bind mount, on the host, with your folder's path:

```sh
sudo chown -R 65532:65532 /srv/skirl-data
```

and restart Skirl, which then makes it private itself. On Windows Skirl leaves the folder's permissions to Windows: keep the data directory in a folder only you may open.

Copying the folder while the server runs can miss the newest changes, which are still in `skirl.db-wal` beside the database: use skirl backup instead.
