# The skirl commands

Everything in Skirl can be done in the browser. The skirl program also has commands for a shell: to back up and restore, to check that the server answers, and to manage people, tokens, topics and templates from a script, or when nobody can sign in any more (an admin who forgot their password, say).

## Running a command

How you start a command depends on how Skirl runs. With the program installed on the machine, type it as shown on this page, for example:

```sh
skirl user list
```

In Docker the image has no shell: run the program inside the container, and tell it where the data is with `--data-dir /data`:

```sh
docker exec skirl /skirl user list --data-dir /data
```

The image sets `SKIRL_DATA_DIR=/data` too, so a command run without `--data-dir` finds the same data. A command that asks for a password also needs `-it`:

```sh
docker exec -it skirl /skirl user add --data-dir /data --admin ann
```

With the systemd service, run it as the service's user, with its data directory:

```sh
sudo -u skirl skirl user list --data-dir /var/lib/skirl
```

The people, token, topic and template commands open the database directly. They work whether or not the server is running; a change they make applies to the running server too. The data directory is `--data-dir`, or the `SKIRL_DATA_DIR` variable, or else `./data` in the folder you are in.

Each command ends with exit status 0 when it worked, 1 when it failed (it says why), and 2 when the command itself was mistyped, so a script can tell them apart.

### What the commands print

Names, labels, topics and templates are chosen by people, and a database or a backup may hold anything. So nothing a command prints can act on your terminal: no control character, such as the escape that starts a terminal's codes for the cursor, colours, the window's title or the clipboard, and no character that turns the text around it the other way, reaches it. A value that holds one is shown in double quotes, with it written as Go writes it: `"ci\x1b]0;title\a"`, `"two\nlines"`, `"\u202egnp.exe"`. So it stays on its own line and in its own column. Every other letter, symbol and emoji is shown as it is. The server's log is escaped the same way, and a JSON log stays JSON. Showing a template with template show writes such a part of it in double quotes too, and template set reads it back unchanged.

Skirl refuses such characters in a name ([error 40093](errors.md#names-search-and-lists)).

A newer skirl updates an older database the first time it opens it, the commands as much as the server: see [What happens to the database](upgrading.md#what-happens-to-the-database).

## The server

### serve

Starts the server: the web app, the API and the push notifications, all on one port.

```sh
skirl serve
```

With nothing set it listens on port 8080 and keeps everything in `./data`. Its settings, as variables or flags, are on [Configuration variables](configuration.md). Its log goes to the terminal (in Docker, to the container's log; with systemd, to the journal): a line when it starts, with the address, the data directory and the version, and one line per request. A request whose client went away before it was answered, as a browser does with a refresh of a list it no longer needs, has the status 499: nobody got an answer, and nothing failed.

Ctrl-C, or stopping the container or the service, stops it: it lets requests in progress finish for up to 10 seconds first. A second Ctrl-C stops it at once.

### health

Asks the server on this machine whether it is up, the way the Docker image's own health check does every 30 seconds.

```sh
skirl health
```

```text
healthy
```

It exits with 0 when the server answers. Otherwise it says what went wrong, such as "connection refused", and exits with 1; `--timeout` is how long it waits for the answer (5 seconds unless given; `--timeout "10 seconds"` and `--timeout 10s` are the same). It asks the address in `SKIRL_LISTEN` (or `--listen`), as the server reads it; with no host, or `0.0.0.0`, it asks this machine. It cannot see a `--listen` given to the server as a flag: set `SKIRL_LISTEN` instead, or give health the same `--listen`.

### version

Says which Skirl this is: its version, the commit it was built from, when, the Go version and the database's schema version.

```sh
skirl version
```

```text
skirl 1.0.0-rc.7
commit 3f3abf3b2e13
built  2026-12-01T09:00:00Z
go     go1.27.4
schema 35
```

The version and what it means: [Where the version shows](upgrading.md#where-the-version-shows).

## Backups

### backup

Writes a copy of the database to a file while the server runs; with `--with-attachments`, one archive with the files people sent too.

```sh
skirl backup --with-attachments /var/backups/skirl-2026-12-01.tar.gz
```

What it holds, where to keep it and how to do it in Docker: [Backup and restore](backup.md).

### restore

Puts a backup back into the data directory. The server must be stopped.

```sh
skirl restore --force /var/backups/skirl-2026-12-01.tar.gz
```

Without `--force` it only restores into an empty data directory. It takes only what skirl backup writes, checked before anything is changed, and refuses a backup that holds anything else, such as a trigger Skirl does not make. The whole of it: [Restoring](backup.md#restoring).

## Beside a running server

The commands for people, tokens and topics open the database themselves, so they work whether the server is running or not. A running server sees what they change at once. When a command takes something away (a person disabled or deleted, a password changed, a token revoked, access to a topic taken away, a topic made private), every open connection that relied on it ends within a second: the app's live updates in a browser, an ntfy app, a script reading a topic. Nothing sent after the command reaches them.

## People

These do what **Admin → People** does: [People and roles](people.md).

### user add

Adds a person. It asks for the password twice (8 characters at least); `--admin` makes them an admin.

```sh
skirl user add --admin ann
```

```text
user ann added (admin)
```

In a script, give the password on the input instead, with `--password-stdin`:

```sh
printf '%s\n' "$NEW_PASSWORD" | skirl user add --password-stdin ben
```

User names are lower case: `Ann` becomes `ann`.

Whether the new person may create topics follows **New people may create topics** in **Admin → Settings**, as **Add person** in the app does ([New people may create topics](admin-settings.md#new-people-may-create-topics)). `--can-create-topics=true` or `--can-create-topics=false` decides instead, whatever the setting says:

```sh
printf '%s\n' "$NEW_PASSWORD" | skirl user add --password-stdin --can-create-topics=false ben
```

### user list

Lists everyone, with their role, whether they may create topics, whether they are disabled, and when they were added.

```sh
skirl user list
```

```text
USERNAME  ROLE    DISPLAY NAME  CREATES TOPICS  STATUS  CREATED
ann       admin   -             yes             active  2026-12-01 09:00Z
ben       member  -             yes             active  2026-12-01 09:05Z
```

### user passwd

Sets a new password, and signs that person out everywhere. This is the way back in for an admin who forgot their password.

```sh
skirl user passwd ann
```

```text
password of ann changed; their browser sessions were ended
```

`--password-stdin` works here as for user add.

### user disable and user enable

Disabling someone signs them out everywhere, stops their tokens and ends what they have open, at once. Enabling them lets them sign in again, and their tokens work again.

```sh
skirl user disable ben
```

```text
user ben disabled; their sessions were ended and their tokens stop working
```

```sh
skirl user enable ben
```

The last active admin cannot be disabled or deleted: the command says "ann is the last active admin".

### user delete

Deletes a person, with their sessions, their tokens, their devices and their access to topics. The messages they sent and their files stay: [Deleting a person](people.md#deleting-a-person).

```sh
skirl user delete ben
```

```text
user ben deleted with their sessions, tokens, devices and topic access; their messages and files stay
```

The command runs apart from the server, and a running server sees it at once ([Beside a running server](#beside-a-running-server)): their sign-ins, tokens and notifications stop, their open streams (the app's live updates, ntfy apps and scripts subscribed as them) end, and nothing sent after the command reaches them, as when they are deleted in **Admin → People**.

## Tokens

These do what **Settings → Access tokens** and **Admin → Tokens** do: [Tokens and access](tokens.md).

### token create

Makes a token for a person. It needs a name (`--name`), and `--read`, `--publish` or both; `--topic` limits it to one topic (which must exist), and `--expires` ends it after a while, written as people write it or short (`"12 hours"` or `12h`, `"30 days"` or `30d`; without it, never).

```sh
skirl token create ann --name backups-cron --topic backups --publish
```

It prints the token and nothing else, once: copy it into the tool then, or catch it in a script.

### token list

Lists the tokens, everyone's or one person's, with their number (ID), the last characters of the secret, what they may do, and when they were last used.

```sh
skirl token list ann
```

```text
ID  USER  NAME          TOKEN            TOPIC    RIGHTS   EXPIRES  LAST USED          STATUS
1   ann   backups-cron  tk_••••••••3f9a  backups  publish  never    2026-12-01 09:10Z  active
```

### token revoke

Ends a token for good, by its ID from token list. A tool still connected with it is cut off at once.

```sh
skirl token revoke 1
```

```text
token 1 revoked
```

## Topics

These do what a topic's **Settings** and **Access** tabs do: [Topics](topics.md). A topic is made by sending to it, or in the app; these commands change one that exists.

### topic list

```sh
skirl topic list
```

```text
TOPIC    VISIBILITY  RETENTION  CREATED BY  CREATED
backups  private     30 days    ann         2026-12-01 09:10Z
```

### topic set

Changes who may use a topic without signing in, and how many days its messages are kept (1 to 3650).

```sh
skirl topic set backups --visibility public_read --retention-days 7
```

```text
topic backups: visibility public_read, retention 7 days
```

A number of days outside 1 to 3650, 0 included, is refused and changes nothing: "invalid retention: want 1 to 3650 days".

The four visibilities are the app's four choices: `private` (**Private**), `public_read` (**Anyone can read**), `public_write` (**Anyone can send**) and `public` (**Public**): [Who can see a topic](topics.md#who-can-see-a-topic).

### topic grant

Lets one person read a topic (`--read`), send to it (`--publish`), or both. Given again, it replaces what they had.

```sh
skirl topic grant backups ben --read --publish
```

```text
ben may now read and publish on backups
```

### topic revoke

Takes that access away again, at once: anything of theirs reading the topic is cut off. From the member who made the topic it takes the topic too: from then on only admins run it, as when an admin presses **Remove** on its **Access** tab ([The Access tab](topics.md#the-access-tab)), and it says so: "ann no longer has access to backups, and no longer runs it".

```sh
skirl topic revoke backups ben
```

```text
ben no longer has access to backups
```

## Templates

These do what **Admin → Templates** does, so templates can live in files and in a repository: [Templates](templates.md).

### template list

Lists the built-in templates and your own, and which of yours replace a built-in one.

```sh
skirl template list
```

### template show

Prints a template as a file you can edit and set again: yours, or the built-in one of that name.

```sh
skirl template show grafana
```

### template set

Saves a template from a file. The name is lower-case letters, digits, `_` and `-`. A template named like a built-in one replaces it. `auto` and `forgejo` are refused: they are other names for `generic` and `gitea`.

```sh
skirl template set backup-report --file backup-report.yml
```

```text
template backup-report created
```

A small `backup-report.yml`:

```yaml
title: 'Backup {{ .status }}'
message: '{{ .host }} finished in {{ .seconds }} s'
```

Instead of `--file`, `--title`, `--message` and `--priority` each take a file holding just that part.

When one of your templates has that name already, it asks before it replaces it, naming when it was last changed and by whom; anything but `y` or `yes` leaves it as it was:

```text
Replace your template backup-report (changed 2026-12-01 08:15Z by ann)? [y/N]
```

`--force` replaces it without asking. Without a terminal to ask on (in a script, a cron job, or with the input coming from a file or a pipe) it does not ask and does not replace: it says "give --force to replace it" and ends with status 1, so a script that deploys templates says `--force` once and on purpose, and none waits for an answer nobody can give. A built-in template of that name is not asked about: your template takes its place, and deleting yours brings it back.

### template delete

Deletes one of your templates. If it replaced a built-in one, the built-in one is back.

```sh
skirl template delete backup-report
```

```text
template backup-report deleted
```

## Help for each command

### Asking the program

The list of commands:

```sh
skirl help
```

Every people, token, topic and template command with its arguments (user, token, topic and template all print the same list):

```sh
skirl user help
```

One command, with what it does and its flags: add `-h` (or `--help`) to any command or subcommand. It prints the help and does nothing else:

```sh
skirl user add -h
```

```sh
skirl serve -h
```

### Every flag

Each command's flags, with their variable where there is one and what they are when not given. This list is made from the program itself, so it is always complete. The flags of serve are on [Configuration variables](configuration.md).

<!-- generated:commands -->
#### skirl backup FILE

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--with-attachments` | – | `false` | also the attachments: FILE is then one archive (tar.gz) |

#### skirl restore FILE

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--force` | – | `false` | replace the database in a data directory that has one |

#### skirl health

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--listen` | `SKIRL_LISTEN` | `:8080` | the address serve listens on |
| `--timeout` | – | `5 seconds` | how long to wait for the answer, such as 5 seconds or 500 ms |

#### skirl template delete

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl template list

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl template set

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--file` | – | none | a template file (YAML) |
| `--force` | – | `false` | replace a template of yours of that name without asking |
| `--message` | – | none | a file holding the message template |
| `--priority` | – | none | a file holding the priority template |
| `--title` | – | none | a file holding the title template |

#### skirl template show

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl token create

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--expires` | – | none | lifetime, such as 12 hours or 30 days (default: never) |
| `--name` | – | none | label |
| `--publish` | – | `false` | allow publishing |
| `--read` | – | `false` | allow subscribing |
| `--topic` | – | none | limit the token to this topic |

#### skirl token list

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl token revoke

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl topic grant

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--publish` | – | `false` | allow publishing |
| `--read` | – | `false` | allow subscribing |

#### skirl topic list

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl topic revoke

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl topic set

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--retention-days` | – | none | days to keep messages, 1 to 3650 |
| `--visibility` | – | none | private, public_read, public_write or public |

#### skirl user add

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--admin` | – | `false` | make the user an admin |
| `--can-create-topics` | – | none | true or false: whether they may create topics (default: as "New people may create topics" in Admin → Settings says) |
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--password-stdin` | – | `false` | read the password from stdin |

#### skirl user delete

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl user disable

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl user enable

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl user list

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |

#### skirl user passwd

| Flag | Environment | Default | What it does |
|---|---|---|---|
| `--data-dir` | `SKIRL_DATA_DIR` | `./data` | data directory |
| `--password-stdin` | – | `false` | read the password from stdin |
<!-- end:commands -->
