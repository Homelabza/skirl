# Wazuh

<!-- generated:setup -->
**Set this up** in the app: **Connect a system → Wazuh** walks you through it, and **Open your setup** goes to the **Send to this topic** tab of each of your topics Wazuh already sends to. The commands there are filled in with this server’s address, the topic and the token.
<!-- end:setup -->

Each Wazuh alert from the level you pick arrives as a readable message: the rule's description as the title, then the agent, the rule, where it happened, the user and address involved, and the log line. A small integration on the Wazuh manager posts the alerts; two checks it comes with say exactly what is wrong when something is.

## Setting it up

**The general version**, with example values (the address `https://notify.example.com`, the topic `wazuh` and the token `tk_replace_with_your_token`): the app's, from the top of this page, have yours, and **New token** there makes the token.

<!-- generated:steps -->
A custom integration on the Wazuh manager posts each alert from the level you pick, as Wazuh wrote it, and the wazuh template makes it readable. Run these on the manager, as root.

1. Put Skirl’s integration in /var/ossec/integrations/; it runs with the Python Wazuh comes with. Running it again replaces both files:

   ```sh
   cat > /var/ossec/integrations/custom-skirl <<'SKIRL_EOF'
   #!/bin/sh
   # SPDX-License-Identifier: AGPL-3.0-only
   #
   # Skirl's Wazuh integration (the Wazuh page of Help, in your Skirl). Wazuh's
   # integrator runs this with the alert file, the <api_key> and the
   # <hook_url>; it runs custom-skirl.py, beside it, with Wazuh's own Python.
   # Install both in /var/ossec/integrations/, owned root:wazuh, mode 750.
   # By hand: custom-skirl --configure, --check-setup or --check-connection.
   dir=$(cd "$(dirname "$0")" && pwd -P)
   py="$dir/../framework/python/bin/python3"
   # Exit 1, never 127: on 127 the integrator logs the whole command line,
   # the token with it.
   if [ ! -x "$py" ]; then
     echo "custom-skirl: Wazuh's Python is not at $py" >&2
     # Not as root: the wazuh user may have made the log a link to any file.
     [ "$(id -u)" = 0 ] || echo "$(date '+%Y/%m/%d %H:%M:%S') custom-skirl: Wazuh's Python is not at $py" >>"$dir/../logs/integrations.log"
     exit 1
   fi
   exec "$py" "$dir/custom-skirl.py" "$@"
   SKIRL_EOF
   cat > /var/ossec/integrations/custom-skirl.py <<'SKIRL_EOF'
   # SPDX-License-Identifier: AGPL-3.0-only
   #
   # Skirl's Wazuh integration (the Wazuh page of Help, in your Skirl): posts
   # each alert Wazuh hands it, unchanged, as JSON to a Skirl topic's address,
   # with the token as a Bearer header. Run by custom-skirl (beside it) as
   #
   #   custom-skirl.py <alert file> <api_key> <hook_url> [debug] [options file] ...
   #
   # which is how wazuh-integratord calls an integration (argv[6] is the
   # <timeout> of its block, 10 s unless set). The standard library only.
   # wazuh-integratord waits for it however long it takes, and every alert
   # after it waits too, so the whole post, from looking up the server's name
   # to the last byte of its answer, ends within 10 s, or 2 s under that
   # <timeout> when it is shorter, however slowly the server answers. It
   # follows no redirect: the alert and the token go to <hook_url>'s server
   # and nowhere else. On failure one line in Wazuh's integrations.log and exit
   # 1 (2 for a wrong address or token), never 127, on which the integrator
   # logs the whole command line, the token with it (as it does for a process
   # something else killed). The token is never logged or printed, nor the
   # address's query. A plain http:// address to another machine still works,
   # and the configure step and the setup check say what that sends unencrypted.
   #
   # By hand, as root, on the manager (the steps on Skirl's Send to this topic):
   #
   #   custom-skirl --configure          puts the <integration> block read from
   #                                     stdin in ossec.conf, in place of any
   #                                     custom-skirl block already there
   #   custom-skirl --check-setup        the files' revision, one block, its
   #                                     address and token, and the
   #                                     integration enabled
   #   custom-skirl --check-connection   posts a sample alert with the block's
   #                                     address and token: OK, or why not
   #
   # Certificates: Wazuh's Python has its own OpenSSL, which looks for them in
   # /usr/local/ssl, where no distribution puts them. This uses SSL_CERT_FILE
   # when it is set, else the system's bundle, else the certifi Wazuh's Python
   # comes with. Verification is never turned off.
   #
   # Files, as root: Wazuh installs /var/ossec/etc and /var/ossec/logs 770
   # wazuh:wazuh, so the wazuh user may rename, remove or plant anything in
   # them, links included, while root runs these. So nothing here follows a
   # link there, or writes into a file it did not just create: ossec.conf is
   # read through a descriptor opened without following a link and checked
   # (a regular file with one name, as Wazuh installs it); the copy and the
   # new ossec.conf are files this step creates (O_EXCL, which never follows a
   # link), the new one renamed over ossec.conf, all relative to a descriptor
   # of /var/ossec/etc itself, so no path is looked up twice. Anything else
   # there is refused with one line, and nothing is changed.
   import datetime
   import errno
   import ipaddress
   import json
   import os
   import re
   import socket
   import ssl
   import stat
   import sys
   import threading
   import time
   import urllib.error
   import urllib.parse
   import urllib.request
   import zlib

   NAME = "custom-skirl"
   # The revision of these two files: a number of their own, raised by one
   # when their content changes, and only then, whatever the release (After an
   # upgrade, on the Wazuh page of Help). It goes in the User-Agent, so a
   # topic's Send to this topic tab can say whether they are the current ones
   # and which steps to repeat if not, and --check-setup prints it first.
   REVISION = 7
   TIMEOUT = 10  # seconds, at most, for the whole post
   WAZUH = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))  # /var/ossec
   LOG = os.path.join(WAZUH, "logs", "integrations.log")
   ETC = os.path.join(WAZUH, "etc")
   CONF = os.path.join(ETC, "ossec.conf")
   BACKUP = "ossec.conf.skirl-backup"  # in ETC
   LOGS = os.path.join(WAZUH, "logs")
   OSSEC_LOG = os.path.join(LOGS, "ossec.log")
   RUN = os.path.join(WAZUH, "var", "run")  # wazuh-integratord-<pid>.pid
   PROC = "/proc"
   NOFOLLOW = os.O_NOFOLLOW | getattr(os, "O_CLOEXEC", 0)
   LINKED = (errno.ELOOP, errno.EMLINK)  # what open says for a link with O_NOFOLLOW (Linux, BSD)

   # Where each distribution Wazuh's manager runs on keeps its trusted
   # certificates, with those added by update-ca-certificates or
   # update-ca-trust (checked in each one's own image, 2026-11-27).
   CA_FILES = (
       "/etc/ssl/certs/ca-certificates.crt",  # Debian, Ubuntu (ca-certificates); Fedora and Amazon Linux 2023 link it to the third
       "/etc/pki/tls/certs/ca-bundle.crt",  # RHEL 7-10, CentOS 7 and Stream 10, Rocky, Alma, Oracle, Fedora, Amazon Linux 2 and 2023
       "/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",  # what the line above links to
       "/etc/ssl/ca-bundle.pem",  # SUSE Linux Enterprise 15, openSUSE Leap 15
       "/var/lib/ca-certificates/ca-bundle.pem",  # what the line above links to
   )

   # A Skirl token: tk_ and 29 of [a-z0-9], or the older skl_ and 43 of base62.
   TOKEN = re.compile(r"\A(?:tk_[a-z0-9]{29}|skl_[0-9A-Za-z]{43})\Z")
   BLOCK = re.compile(r"<integration>(?:(?!</integration>).)*?<name>\s*custom-skirl\s*</name>.*?</integration>", re.S)


   def log(line):
       """One line in Wazuh's integrations.log, as the built-in integrations write theirs.

       Never through a link, nor into a file with another name too; as root, never
       one it would create (it would be root's, so Wazuh could not write it)."""
       flags = os.O_WRONLY | os.O_APPEND | os.O_NONBLOCK | NOFOLLOW | (os.O_CREAT if os.geteuid() != 0 else 0)
       try:
           fd = os.open(LOG, flags, 0o660)
       except OSError:
           return
       try:
           st = os.fstat(fd)
           if stat.S_ISREG(st.st_mode) and st.st_nlink == 1:
               os.write(fd, ("%s %s: %s\n" % (time.strftime("%Y/%m/%d %H:%M:%S"), NAME, line.replace("\n", " "))).encode("utf-8"))
       except OSError:
           pass
       finally:
           os.close(fd)


   def where(url):
       """The address without its query (which may hold the token) or credentials.

       Only printable ASCII: an address a server answered with (a redirect's)
       never puts a terminal's control characters on the screen."""
       try:
           u = urllib.parse.urlsplit(url)
           text = "%s://%s%s%s" % (u.scheme, u.hostname or "", ":%d" % u.port if u.port else "", u.path)
       except ValueError:
           return "an address that does not parse"
       return re.sub(r"[^\x21-\x7e]", "?", text)


   def loopback(host):
       """Whether host is this machine: localhost, or a loopback address."""
       host = (host or "").lower().rstrip(".")
       if host == "localhost" or host.endswith(".localhost"):
           return True
       try:
           ip = ipaddress.ip_address(host)
       except ValueError:
           try:  # 127.1 and the other forms the resolver reads as an IPv4 address
               ip = ipaddress.IPv4Address(socket.inet_aton(host))
           except (OSError, ValueError):
               return False
       return ip.is_loopback or bool(getattr(ip, "ipv4_mapped", None) and ip.ipv4_mapped.is_loopback)


   def plain_warning(url):
       """What to say about a plain http:// <hook_url> to another machine, or None.

       It still works (a LAN without HTTPS), but the token and every alert cross
       the network unencrypted."""
       u = urllib.parse.urlsplit(url)
       if u.scheme != "http" or loopback(u.hostname):
           return None
       return (
           "Warning: the address is plain http:// to %s, so the token and every alert cross the network unencrypted, "
           "and anyone on the way can read them and send with the token; use Skirl's https:// address if it has one"
           % re.sub(r"[^\x21-\x7e]", "?", u.hostname or "")
       )


   def address_problem(url):
       """Why <hook_url> is not an address to post to, or None."""
       if not url:
           return "<hook_url> is empty"
       if re.search(r"[^\x21-\x7e]", url):
           return "<hook_url> has a space or a character an address never has"
       try:
           u = urllib.parse.urlsplit(url)
           u.port  # raises ValueError for a port that is not a number
       except ValueError:
           return "<hook_url> is not an address"
       if u.scheme not in ("http", "https"):
           return "<hook_url> must start with https:// or http://"
       if not u.hostname:
           return "<hook_url> has no server name"
       if u.path.strip("/") == "":
           return "<hook_url> has no topic after the server's name"
       return None


   def token_problem(token):
       """Why <api_key> is not a Skirl token, or None. Never says what it is."""
       if token == "" or TOKEN.match(token):
           return None
       if "\u2022" in token:
           return "<api_key> has dots in it, so it is not a token: until there is one, the topic's Send to this topic tab shows a box where the token goes; make one there with New token, then run the configure step it shows"
       return "<api_key> is not a Skirl token (%d characters; a token is tk_ and 29 letters and digits): copy it again from the topic's Send to this topic tab" % len(token)


   def trust():
       """A TLS context that verifies, and where its certificates came from; or None and what to set."""
       named = os.environ.get("SSL_CERT_FILE")
       if named:
           try:
               return ssl.create_default_context(cafile=named), "SSL_CERT_FILE (%s)" % named
           except (OSError, ssl.SSLError) as e:
               return None, "SSL_CERT_FILE is %s, which has no certificates to read (%s)" % (named, type(e).__name__)
       for path in CA_FILES:
           if os.path.isfile(path):
               try:
                   return ssl.create_default_context(cafile=path), path
               except (OSError, ssl.SSLError):
                   continue
       try:
           import certifi

           return ssl.create_default_context(cafile=certifi.where()), "certifi %s, in Wazuh's Python" % certifi.__version__
       except Exception:
           pass
       return None, (
           "no trusted certificates to check Skirl's with: none of %s exists, and Wazuh's Python has no certifi; "
           "install this system's ca-certificates package, or set SSL_CERT_FILE to its CA bundle for wazuh-manager "
           "(systemctl edit wazuh-manager, then [Service] Environment=SSL_CERT_FILE=/path/to/bundle)" % ", ".join(CA_FILES)
       )


   def why(e, url, came_from, timeout, token):
       """What went wrong with a post, in words, without the token or the query."""
       host = urllib.parse.urlsplit(url).hostname
       if isinstance(e, urllib.error.HTTPError):
           if e.code in (401, 403) and not token:
               return "Skirl wants a token for this topic (HTTP %d): the block has no <api_key>" % e.code
           if e.code in (401, 403):
               return "Skirl refused the token (HTTP %d): make a new one on the topic's Send to this topic tab, then run the configure step again" % e.code
           if e.code == 404:
               return "HTTP 404: Skirl has no topic at this address"
           if 300 <= e.code < 400:
               to = e.headers.get("Location", "") if e.headers else ""
               try:
                   to = " to %s" % where(urllib.parse.urljoin(url, to)) if to else ""
               except ValueError:
                   to = " to an address that does not parse"
               return (
                   "HTTP %d, a redirect%s: the integration follows none, so the alert and the token go nowhere else; "
                   "put Skirl's own address in <hook_url> (its https:// one if it has one), then run the configure step again" % (e.code, to)
               )
           return "HTTP %d" % e.code
       reason = getattr(e, "reason", e)
       if isinstance(reason, ssl.SSLCertVerificationError):
           return "the certificate of %s is not trusted (%s), checked against %s" % (host, reason.verify_message, came_from)
       if isinstance(reason, ssl.SSLError):
           return "the secure connection to %s failed (%s)" % (host, reason.reason or type(reason).__name__)
       if isinstance(reason, socket.gaierror):
           return "cannot find the name %s (DNS)" % host
       if isinstance(reason, ConnectionRefusedError):
           return "%s refused the connection: nothing listens at that address and port" % host
       if isinstance(reason, (socket.timeout, TimeoutError)):
           return "%s did not answer within %d s" % (host, timeout)
       return "%s: %s" % (type(reason).__name__, reason)


   class NoRedirect(urllib.request.HTTPRedirectHandler):
       """Follows no redirect: urllib would turn the POST into a GET, send the
       token to wherever the answer points, and call it done. Every 3xx answer
       is an error instead (why() says so), its Location not even read here."""

       def refuse(self, req, fp, code, msg, headers):
           return None

       http_error_300 = http_error_301 = http_error_302 = http_error_303 = http_error_307 = http_error_308 = refuse

       def redirect_request(self, req, fp, code, msg, headers, newurl):
           return None


   def attempt(url, token, body, timeout):
       """One post, as post() runs it: None, or what went wrong."""
       headers = {"Content-Type": "application/json", "User-Agent": "wazuh-%s/%d" % (NAME, REVISION)}
       if token:
           headers["Authorization"] = "Bearer " + token
       context, came_from = None, ""
       if url.startswith("https:"):
           context, came_from = trust()
           if context is None:
               return came_from
       try:
           handlers = [NoRedirect()] + ([urllib.request.HTTPSHandler(context=context)] if context else [])
           req = urllib.request.Request(url, data=body, headers=headers, method="POST")
           with urllib.request.build_opener(*handlers).open(req, timeout=timeout) as res:
               res.read(65536)
           return None
       except Exception as e:  # HTTP, TLS, DNS, refused, timed out
           return why(e, url, came_from, timeout, token)


   def post(url, token, body, timeout):
       """Posts body; returns None, or what went wrong, within timeout seconds in all.

       A socket's timeout is per read, so a server that answers a byte at a time
       would keep it going for ever, and a name lookup has none at all: the post
       runs beside, and is given up at the deadline (main() then ends the
       process without waiting for it)."""
       done = []
       worker = threading.Thread(target=lambda: done.append(attempt(url, token, body, timeout)), name=NAME, daemon=True)
       worker.start()
       worker.join(timeout)
       if done:
           return done[0]
       return "%s did not finish answering within %d s" % (urllib.parse.urlsplit(url).hostname, timeout)


   def deliver(argv):
       """What wazuh-integratord runs: one alert, posted."""
       if len(argv) < 4 or not argv[1]:
           log("needs the alert file and <hook_url> (check the <integration> block in ossec.conf)")
           return 2
       alert_file, token, url = argv[1], argv[2], argv[3]
       problem = address_problem(url) or token_problem(token)
       if problem:
           log("not sent: in ossec.conf, the %s" % problem)
           return 2
       timeout = TIMEOUT
       if len(argv) > 6 and argv[6].isdigit():
           timeout = max(1, min(TIMEOUT, int(argv[6]) - 2))
       try:
           with open(alert_file, "rb") as f:
               body = f.read().strip()
           alert = json.loads(body)
       except (OSError, ValueError) as e:
           log("could not read the alert %s: %s (is <alert_format>json</alert_format> set?)" % (alert_file, type(e).__name__))
           return 3
       rule = alert.get("rule") if isinstance(alert, dict) else None
       what = "alert %s (rule %s) to %s" % (
           alert.get("id", "?") if isinstance(alert, dict) else "?",
           rule.get("id", "?") if isinstance(rule, dict) else "?",
           where(url),
       )
       problem = post(url, token, body, timeout)
       if problem:
           log("could not post %s: %s" % (what, problem))
           return 1
       return 0


   # --- By hand ----------------------------------------------------------------


   def field(block, tag):
       m = re.search(r"<%s>\s*(.*?)\s*</%s>" % (tag, tag), block, re.S)
       return m.group(1) if m else ""


   class Refused(Exception):
       """A file or folder is not as Wazuh installs it: one line saying which and why."""


   def owners(uid, gid):
       """user:group, by name where the system has one."""
       try:
           import grp
           import pwd

           return "%s:%s" % (pwd.getpwuid(uid).pw_name, grp.getgrgid(gid).gr_name)
       except (ImportError, KeyError):
           return "%d:%d" % (uid, gid)


   def open_etc():
       """A descriptor of /var/ossec/etc itself, with /var/ossec's and its own stat.

       /var/ossec must be root's alone (Wazuh installs it 750 root:wazuh), so no
       one else can put another folder in place of etc; etc is opened without
       following a link, and whatever is done in it is done through this."""
       top = os.open(WAZUH, os.O_RDONLY | os.O_DIRECTORY | getattr(os, "O_CLOEXEC", 0))
       try:
           st = os.fstat(top)
           if st.st_uid not in (0, os.geteuid()) or st.st_mode & 0o022:
               raise Refused(
                   "%s is %s, mode %03o, so someone other than root can change what is in it (Wazuh installs it root:wazuh, mode 750)"
                   % (WAZUH, owners(st.st_uid, st.st_gid), stat.S_IMODE(st.st_mode))
               )
           try:
               etc = os.open("etc", os.O_RDONLY | os.O_DIRECTORY | NOFOLLOW, dir_fd=top)
           except OSError as e:
               if e.errno in LINKED + (errno.ENOTDIR,):
                   raise Refused("%s is a link, or not a folder, where Wazuh installs a folder: someone other than root may have put it there" % ETC)
               raise
           return etc, st, os.fstat(etc)
       finally:
           os.close(top)


   def read_conf():
       """ossec.conf's bytes, a descriptor of /var/ossec/etc, and ossec.conf's stat.

       Read through a descriptor of the file itself, opened without following a
       link, and refused unless it is a regular file with one name, of Wazuh's
       group and readable by it, owned by root (or by wazuh, as Wazuh's API leaves
       it when it puts its own copy back): so it is ossec.conf, not a file
       someone renamed or linked there, and nothing in it is new to wazuh."""
       etc, top, etc_st = open_etc()
       try:
           try:
               fd = os.open("ossec.conf", os.O_RDONLY | os.O_NONBLOCK | NOFOLLOW, dir_fd=etc)
           except OSError as e:
               if e.errno in LINKED:
                   raise Refused("%s is a link, where Wazuh installs a file: someone other than root may have put it there" % CONF)
               raise OSError(e.errno, e.strerror, CONF)
           with os.fdopen(fd, "rb") as f:
               st = os.fstat(f.fileno())
               if not stat.S_ISREG(st.st_mode):
                   raise Refused("%s is not a regular file, where Wazuh installs one" % CONF)
               if st.st_nlink != 1:
                   raise Refused("%s has %d names (hard links), so it may be another file too: Wazuh installs it with one" % (CONF, st.st_nlink))
               if st.st_uid not in (0, os.geteuid(), etc_st.st_uid) or st.st_gid != top.st_gid or not st.st_mode & stat.S_IRGRP:
                   raise Refused(
                       "%s is %s, mode %03o, where Wazuh installs it %s, mode 660: if you changed that yourself, put it back with chown and chmod"
                       % (CONF, owners(st.st_uid, st.st_gid), stat.S_IMODE(st.st_mode), owners(0, top.st_gid))
                   )
               raw = f.read()
           return raw, etc, st
       except BaseException:
           os.close(etc)
           raise


   def create(etc, name, data, uid, like):
       """A new file in etc holding data, owned by uid (-1: whoever runs this) with the group and mode of like (a stat).

       O_EXCL: if anything has that name, a link included, nothing is opened. The
       owner, group and mode are set through the descriptor, never by name."""
       fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | NOFOLLOW, 0o600, dir_fd=etc)
       try:
           left = memoryview(data)
           while left:
               left = left[os.write(fd, left) :]
           os.fchown(fd, uid, like.st_gid)
           os.fchmod(fd, stat.S_IMODE(like.st_mode) & 0o777)
           os.fsync(fd)
       except BaseException:
           os.close(fd)
           os.unlink(name, dir_fd=etc)
           raise
       os.close(fd)


   def keep_copy(etc, data, like):
       """The first run's copy of ossec.conf; True if made now, False if the one there is kept.

       The copy there must be a file root made (by an earlier run): anything else
       is refused rather than left, as only someone other than root put it there."""
       try:
           create(etc, BACKUP, data, -1, like)
           return True
       except FileExistsError:
           pass
       st = os.stat(BACKUP, dir_fd=etc, follow_symlinks=False)
       if not stat.S_ISREG(st.st_mode) or st.st_nlink != 1 or st.st_uid not in (0, os.geteuid()):
           what = "a link" if stat.S_ISLNK(st.st_mode) else "not a file root made" if stat.S_ISREG(st.st_mode) else "not a file"
           raise Refused(
               "%s is %s, so not the copy this step makes: someone other than root may have put it there; look at it and move it away, then run this again"
               % (os.path.join(ETC, BACKUP), what)
           )
       return False


   def replace_conf(etc, data, like):
       """ossec.conf with data, by a new file renamed over it: owner, group and mode as like (a stat)."""
       tmp = ".ossec.conf.skirl-%s" % os.urandom(8).hex()
       create(etc, tmp, data, like.st_uid, like)
       try:
           os.rename(tmp, "ossec.conf", src_dir_fd=etc, dst_dir_fd=etc)
       except BaseException:
           os.unlink(tmp, dir_fd=etc)
           raise
       try:
           os.fsync(etc)
       except OSError:
           pass


   def blocks():
       """The custom-skirl <integration> blocks in ossec.conf, read as read_conf reads it."""
       raw, etc, _ = read_conf()
       os.close(etc)
       return BLOCK.findall(raw.decode("utf-8", errors="replace"))


   def configure():
       """--configure: the block on stdin, in place of every custom-skirl block in ossec.conf."""
       given = sys.stdin.read()
       if field(given, "name") != NAME:
           print("Not changed: the block on stdin is not one with <name>%s</name>." % NAME)
           return 2
       url, token, level = field(given, "hook_url"), field(given, "api_key"), field(given, "level")
       problem = address_problem(url) or token_problem(token) or ("" if token else "<api_key> is empty")
       if not problem and not (level.isdigit() and 0 <= int(level) <= 16):
           problem = "<level> must be a number from 0 to 16"
       if problem:
           print("Not changed: the %s." % problem)
           return 2
       try:
           raw, etc, st = read_conf()
       except Refused as e:
           print("Not changed: %s." % e)
           return 1
       except OSError as e:
           print("Not changed: cannot read %s (%s). Run it as root on the Wazuh manager." % (CONF, e.strerror))
           return 1
       try:
           text = raw.decode("utf-8")
           old = BLOCK.findall(text)
           block = (
               "<ossec_config>\n  <integration>\n    <name>%s</name>\n    <hook_url>%s</hook_url>\n    <api_key>%s</api_key>\n"
               "    <level>%s</level>\n    <alert_format>json</alert_format>\n  </integration>\n</ossec_config>\n"
           ) % (NAME, url, token, int(level))
           new = BLOCK.sub("", text)
           new = re.sub(r"\n?<ossec_config>\s*</ossec_config>[ \t]*\n?", "\n", new)  # the wrappers left empty
           new = new.rstrip("\n") + "\n\n" + block
           # The first run keeps ossec.conf as it was before Skirl touched it; a
           # later run leaves that copy alone, so it is never Skirl's own version.
           # Both are files made here, never one that was there (see the top).
           first = keep_copy(etc, raw, st)
           replace_conf(etc, new.encode("utf-8"), st)
       except UnicodeDecodeError:
           print("Not changed: %s is not UTF-8 text." % CONF)
           return 1
       except Refused as e:
           print("Not changed: %s." % e)
           return 1
       except OSError as e:
           print("Not changed: cannot write %s (%s). Run it as root on the Wazuh manager." % (CONF, e.strerror))
           return 1
       finally:
           os.close(etc)
       backup = os.path.join(ETC, BACKUP)
       was = "as it was: %s" % backup if first else "as it was before Skirl first changed it: %s, kept" % backup
       if not old:
           print("Added Skirl's block to %s (%s)." % (CONF, was))
       else:
           print("Replaced %s in %s with this one (%s)." % ("the custom-skirl block" if len(old) == 1 else "the %d custom-skirl blocks" % len(old), CONF, was))
       if plain_warning(url):
           print("%s." % plain_warning(url))
       return 0


   def the_block():
       """The one custom-skirl block's address and token, or None and why not."""
       try:
           found = blocks()
       except Refused as e:
           return None, str(e)
       except OSError as e:
           return None, "cannot read %s (%s): run it as root on the Wazuh manager" % (CONF, e.strerror)
       if not found:
           return None, "%s has no custom-skirl block: run the configure step" % CONF
       if len(found) > 1:
           return None, "%s has %d custom-skirl blocks, so each alert is sent %d times: run the configure step again" % (CONF, len(found), len(found))
       return (field(found[0], "hook_url"), field(found[0], "api_key")), None


   # --- What wazuh-integratord said when it started ----------------------------
   #
   # It says whether it enabled custom-skirl once, when it starts, in ossec.log
   # (in /var/ossec/logs/ossec.json too, or only, if <logging> in ossec.conf
   # says json). Wazuh's monitord rotates that log: just after midnight into
   # logs/wazuh/<year>/<Mon>/ossec-<dd>.log.gz, named for the day that ended,
   # and whenever it reaches monitord.size_rotate (512 MB) into
   # ossec-<dd>-<nnn>.log.gz, named for that day; it deletes them after
   # monitord.keep_log_days (31). So a day after the manager started, what its
   # integrator said is in an archive.
   # When it started is the kernel's record (integratord()), and it also says
   # where that can be: in the logs of that day. So the check reads ossec.log,
   # then the archives named for that day, the day after (a start just before
   # midnight) and the day before (the seconds after midnight before the
   # rotation, or a shell in another time zone), newest first, and no others:
   # an older log cannot hold that start, a newer one says nothing of it. Every
   # folder and file there is wazuh's, so each is opened without following a
   # link, a file only if it is a regular one, and at most LOG_BUDGET bytes are
   # read in all, from at most LOG_FILES files, what an archive unpacks to
   # counted as well as its own size.
   LOG_BUDGET = 256 << 20
   LOG_FILES = 256
   ARCHIVED = re.compile(r"\Aossec-(\d\d)(?:-(\d{3}))?\.(log|json)(\.gz)?\Z")
   MONTHS = ("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")
   STARTED = "INFO: Started (pid: %d)."
   ENABLING = "INFO: Enabling integration for: '%s'." % NAME
   ENABLE_WAIT = 120  # seconds: it waits up to 99 for the alerts queue before it enables anything


   def integratord():
       """The running wazuh-integratord's pid and when it started (seconds since the epoch), or None.

       Found as wazuh-control finds it, by the name of its pid file in var/run
       (only the names are read: var/run is wazuh's too), and taken only if the
       process with that pid is wazuh-integratord, by the name the kernel gives it
       in /proc/<pid>/stat (cut to 15 characters), so a pid file left behind is
       never taken for it. When it started is the kernel's record too: field 22
       of that line, in clock ticks after the boot, which btime in /proc/stat
       dates (to the second, so up to a second early). That is when the daemon
       forked, just after it read ossec.conf, a second or so before it wrote
       Started. A restart of the manager, the machine or the container starts a
       new one; in a container often with the pid the last one had, which only
       the time tells apart."""
       try:
           names = os.listdir(RUN)
       except FileNotFoundError:
           names = []
       pids = [int(m.group(1)) for m in (re.match(r"\Awazuh-integratord-(\d+)\.pid\Z", n) for n in names) if m]
       found = []
       try:
           with open(os.path.join(PROC, "stat"), "rb") as f:
               boot = int(re.search(r"^btime (\d+)$", f.read(1 << 20).decode("ascii", "replace"), re.M).group(1))
       except (OSError, AttributeError):
           return None
       for pid in pids:
           try:
               with open(os.path.join(PROC, str(pid), "stat"), "rb") as f:
                   line = f.read(4096).decode("utf-8", "replace")
               fields = line[line.rindex(")") + 1 :].split()
               if line.split(" ", 1)[0] == str(pid) and line[line.index("(") + 1 : line.rindex(")")] == "wazuh-integratord"[:15]:
                   found.append((boot + int(fields[19]) / os.sysconf("SC_CLK_TCK"), pid))
           except (OSError, ValueError, IndexError):
               continue
       if not found:
           return None
       start, pid = max(found)
       return pid, start


   def opened(parent, name, path, folder=False):
       """name in the folder parent (a descriptor), opened without following a link; None if nothing has that name.

       A folder must be one, and a file a regular one: never a pipe, which would
       keep the check waiting."""
       try:
           fd = os.open(name, os.O_RDONLY | os.O_NONBLOCK | NOFOLLOW | (os.O_DIRECTORY if folder else 0), dir_fd=parent)
       except OSError as e:
           if e.errno == errno.ENOENT:
               return None
           if folder and e.errno in LINKED + (errno.ENOTDIR,):
               raise Refused("%s is a link, or not a folder, where Wazuh keeps its old logs: someone other than root may have put it there" % path)
           if e.errno in LINKED:
               raise Refused("%s is a link, where Wazuh writes its log: someone other than root may have put it there" % path)
           raise OSError(e.errno, e.strerror, path)
       if not folder and not stat.S_ISREG(os.fstat(fd).st_mode):
           os.close(fd)
           raise Refused("%s is not a regular file, where Wazuh writes its log: someone other than root may have put it there" % path)
       return fd


   def folder(top, parts):
       """A descriptor of LOGS/<parts...> (top is LOGS's), each part opened without following a link; None if one is not there."""
       fd, path = top, LOGS
       for part in parts:
           path = os.path.join(path, part)
           try:
               inner = opened(fd, part, path, folder=True)
           finally:
               if fd != top:
                   os.close(fd)
           if inner is None:
               return None, path
           fd = inner
       return fd, path


   def logs(start, kind):
       """The logs that may hold what wazuh-integratord wrote at start, newest first: (descriptor, archived with gzip).

       ossec.<kind> (log or json), then its archives of the day of start, the day
       after and the day before (above); in a day, the last one Wazuh wrote first.
       While Wazuh compresses one, both it and its .gz are there: it, being whole."""
       top = os.open(LOGS, os.O_RDONLY | os.O_DIRECTORY | NOFOLLOW | getattr(os, "O_CLOEXEC", 0))
       try:
           fd = opened(top, "ossec.%s" % kind, os.path.join(LOGS, "ossec.%s" % kind))
           if fd is not None:
               yield fd, False
           day, today = datetime.date.fromtimestamp(start), datetime.date.today()
           for d in (day + datetime.timedelta(days=1), day, day - datetime.timedelta(days=1)):
               if d > today:
                   continue
               month, path = folder(top, ("wazuh", str(d.year), MONTHS[d.month - 1]))
               if month is None:
                   continue
               try:
                   try:
                       names = os.listdir(month)
                   except OSError as e:
                       raise OSError(e.errno, e.strerror, path)
                   found = {}
                   for n in names:
                       m = ARCHIVED.match(n)
                       if m and int(m.group(1)) == d.day and m.group(3) == kind and (int(m.group(2) or 0) not in found or not m.group(4)):
                           found[int(m.group(2) or 0)] = n
                   for n in (found[k] for k in sorted(found, reverse=True)):
                       fd = opened(month, n, os.path.join(path, n))
                       if fd is not None:
                           yield fd, n.endswith(".gz")
               finally:
                   os.close(month)
       finally:
           os.close(top)


   def chunks(fd, gzipped, budget):
       """A log's bytes (fd: a descriptor, closed here), as long as budget (a one-item list, used up) lasts.

       Wazuh writes an archive as one gzip member (gzopen, gzwrite, gzclose), so
       only that one is unpacked; each byte read and each byte it unpacks to
       count, so a small archive that unpacks to a huge one, or one Wazuh is
       still writing, ends the reading early, never late. Of a file too large to
       read whole, the end: its newest lines."""
       with os.fdopen(fd, "rb", buffering=0) as f:
           if not gzipped:
               size = os.fstat(f.fileno()).st_size
               if size > budget[0]:
                   f.seek(size - budget[0])
           z = zlib.decompressobj(16 + zlib.MAX_WBITS) if gzipped else None
           data = b""
           while budget[0] > 0 and not (z and z.eof):
               if not data:
                   data = f.read(min(1 << 20, budget[0]))
                   if not data:
                       return
                   budget[0] -= len(data)
               if not z:
                   out, data = data, b""
               else:
                   out = z.decompress(data, max(1, min(1 << 20, budget[0])))
                   data = z.unconsumed_tail
                   budget[0] -= len(out)
               if out:
                   yield out


   def said(chunks, kind):
       """What wazuh-integratord wrote in a log, oldest first: ("2026/12/01 19:48:25", "INFO: Started (pid: 2260).")."""
       mark = b" wazuh-integratord: " if kind == "log" else b'"tag":"wazuh-integratord"'
       lines, rest = [], b""
       for chunk in chunks:
           chunk = rest + chunk
           cut = chunk.rfind(b"\n") + 1
           rest = chunk[cut:][-65536:]  # the line not ended yet: none of Wazuh's is longer
           if mark in chunk[:cut]:
               lines.extend(l for l in chunk[:cut].split(b"\n") if mark in l)
       if mark in rest:
           lines.append(rest)
       out = []
       for line in lines:
           text = line.decode("utf-8", "replace")
           if kind == "log":
               m = re.match(r"(\d{4}/\d\d/\d\d \d\d:\d\d:\d\d) wazuh-integratord: (.*)\Z", text)
               if m:
                   out.append((m.group(1), m.group(2)))
               continue
           try:  # {"timestamp":"2026/12/01 19:48:25","tag":"wazuh-integratord","level":"info","description":"Started (pid: 2260)."}
               j = json.loads(text)
               if j["tag"] == "wazuh-integratord":
                   out.append((j["timestamp"], "%s: %s" % (j["level"].upper(), j["description"])))
           except (ValueError, KeyError, TypeError, AttributeError):
               pass
       return out


   def near(at, start):
       """Whether a log's time (local, to the second) is when a process that started at start wrote Started."""
       try:
           return start - 3 <= time.mktime(time.strptime(at, "%Y/%m/%d %H:%M:%S")) <= start + 60
       except (ValueError, OverflowError):
           return False


   def after_start(pid, start):
       """What wazuh-integratord wrote after it started as pid at start, oldest first; None if no log Wazuh keeps records that start."""
       budget, files = [LOG_BUDGET], 0
       for kind in ("log", "json"):
           seen = []
           found = logs(start, kind)
           try:
               for fd, gzipped in found:
                   files += 1
                   try:
                       seen = said(chunks(fd, gzipped, budget), kind) + seen
                   except zlib.error:
                       pass  # not an archive Wazuh wrote: nothing in it counts
                   for i in range(len(seen) - 1, -1, -1):
                       if seen[i][1] == STARTED % pid and near(seen[i][0], start):
                           after = []
                           for _, text in seen[i + 1 :]:
                               if text.startswith("INFO: Started (pid: "):
                                   break
                               after.append(text)
                           return after
                   if budget[0] <= 0 or files >= LOG_FILES:
                       return None
           finally:
               found.close()
       return None


   def enabled():
       """Whether wazuh-integratord enabled custom-skirl at its last start, after ossec.conf last changed.

       True, False, or None when no log says (not counted as wrong: the
       connection check and the test alert tell); and the line that says so."""
       try:
           running = integratord()
       except OSError as e:
           return False, "cannot read %s (%s)" % (RUN, e.strerror)
       if running is None:
           return False, "wazuh-integratord is not running: restart the manager; if it stops again, %s says why" % OSSEC_LOG
       pid, start = running
       try:
           if os.lstat(CONF).st_mtime > start + 1:
               return False, "ossec.conf changed after wazuh-integratord last started: restart the manager"
       except OSError:
           pass
       try:
           after = after_start(pid, start)
       except Refused as e:
           return False, str(e)
       except OSError as e:
           return False, "cannot read %s (%s)" % (e.filename or LOGS, e.strerror)
       since = time.strftime("%Y/%m/%d %H:%M:%S", time.localtime(start))
       if after is None:
           return None, (
               "Cannot tell whether wazuh-integratord enabled custom-skirl: it has run since %s, and no log Wazuh still keeps records that start; "
               "to be sure, run --check-connection, then send the test alert" % since
           )
       if ENABLING in after:
           return True, "wazuh-integratord: Enabling integration for: '%s'" % NAME
       if time.time() - start < ENABLE_WAIT and not any("'%s'" % NAME in text for text in after):
           return False, "wazuh-integratord started %d s ago and has not said yet whether it enabled custom-skirl: run this again in two minutes" % max(0, time.time() - start)
       return False, "wazuh-integratord did not enable custom-skirl when it last started, at %s: restart the manager; if it still does not, %s says why" % (since, OSSEC_LOG)


   def check_setup():
       """--check-setup: the files' revision, the block, its address and token, and the integration enabled."""
       bad = 0

       def say(ok, what):
           nonlocal bad
           bad += 0 if ok else 1
           print(("%s" if ok else "Wrong: %s") % what)

       print("files: revision %d" % REVISION)
       got, problem = the_block()
       say(not problem, problem or "ossec.conf: one custom-skirl block")
       if got:
           url, token = got
           problem = address_problem(url)
           say(not problem, problem or "address: %s" % where(url))
           if not problem and plain_warning(url):
               print(plain_warning(url))  # it works: said, not counted as wrong
           if not problem and "template=wazuh" not in urllib.parse.urlsplit(url).query:
               say(False, "the address has no ?template=wazuh, so alerts arrive as Wazuh's raw JSON")
           problem = token_problem(token) or ("" if token else "<api_key> is empty")
           say(not problem, problem or "token: a Skirl token")
           if url.startswith("https:"):
               context, came_from = trust()
               say(context is not None, "certificates: %s" % came_from if context else came_from)
       ok, line = enabled()
       if ok is None:
           print(line)  # nothing says it is wrong: said, not counted as wrong
       else:
           say(ok, line)
       print("OK" if not bad else "Not ready: fix what is wrong above.")
       return 0 if not bad else 1


   def check_connection():
       """--check-connection: a sample alert, posted as the integrator would."""
       got, problem = the_block()
       if not got:
           print("Not sent: %s." % problem)
           return 1
       url, token = got
       problem = address_problem(url) or token_problem(token)
       if problem:
           print("Not sent: the %s." % problem)
           return 2
       host = socket.gethostname()
       alert = {
           "timestamp": time.strftime("%Y-%m-%dT%H:%M:%S.000%z"),
           "rule": {"level": 3, "description": "Skirl's connection check from %s" % host, "id": "0", "groups": ["skirl"]},
           "agent": {"id": "000", "name": host},
           "manager": {"name": host},
           "id": "%d.0" % time.time(),
           "location": "custom-skirl --check-connection",
           "full_log": "Sent by hand with ossec.conf's address and token: the manager reaches Skirl.",
       }
       problem = post(url, token, json.dumps(alert).encode(), TIMEOUT)
       if problem:
           print("Failed: %s." % problem)
           return 1
       print("OK: Skirl took the sample alert (%s). It is in the topic, as \"Skirl's connection check\", unless Everything else is unticked." % where(url))
       return 0


   def main(argv):
       if argv[1:2] == ["--configure"]:
           return configure()
       if argv[1:2] == ["--check-setup"]:
           return check_setup()
       if argv[1:2] == ["--check-connection"]:
           return check_connection()
       return deliver(argv)


   if __name__ == "__main__":
       code = main(sys.argv)
       if any(t.name == NAME and t.is_alive() for t in threading.enumerate()):
           # A post given up at its deadline: end now, without waiting for it.
           sys.stdout.flush()
           os._exit(code)
       sys.exit(code)
   SKIRL_EOF
   ```

2. Give both files the owner and mode Wazuh requires:

   ```sh
   chown root:wazuh /var/ossec/integrations/custom-skirl /var/ossec/integrations/custom-skirl.py
   chmod 750 /var/ossec/integrations/custom-skirl /var/ossec/integrations/custom-skirl.py
   ```

3. Have the manager send its alerts here, from the level picked above. This puts Skirl’s block in ossec.conf in place of any custom-skirl block already there, so running it again changes the block rather than adding a second. It says Added the first time, Replaced after that:

   ```sh
   /var/ossec/integrations/custom-skirl --configure <<'SKIRL_EOF'
   <integration>
     <name>custom-skirl</name>
     <hook_url>https://notify.example.com/wazuh?template=wazuh</hook_url>
     <api_key>tk_replace_with_your_token</api_key>
     <level>7</level>
     <alert_format>json</alert_format>
   </integration>
   SKIRL_EOF
   ```

   ```text
   Added Skirl's block to /var/ossec/etc/ossec.conf (as it was: /var/ossec/etc/ossec.conf.skirl-backup).
   ```

4. Restart the manager:

   ```sh
   systemctl restart wazuh-manager
   ```

5. Check the setup: the files’ revision, one block, its address and token, the certificates Skirl’s is checked against, and the integration enabled. Each line says what it checked, or Wrong and what to do. The certificates line names this system’s file: /etc/pki/tls/certs/ca-bundle.crt on Red Hat, CentOS, Rocky, Alma, Oracle and Amazon Linux 2, /etc/ssl/ca-bundle.pem on SUSE:

   ```sh
   /var/ossec/integrations/custom-skirl --check-setup
   ```

   ```text
   files: revision 7
   ossec.conf: one custom-skirl block
   address: https://notify.example.com/wazuh
   token: a Skirl token
   certificates: /etc/ssl/certs/ca-certificates.crt
   wazuh-integratord: Enabling integration for: 'custom-skirl'
   OK
   ```

6. Check the connection: this sends a sample alert with ossec.conf’s address and token, as the manager will, and says OK or exactly what is wrong (the certificate, the token, the address):

   ```sh
   /var/ossec/integrations/custom-skirl --check-connection
   ```

   ```text
   OK: Skirl took the sample alert (https://notify.example.com/wazuh). It is in the topic, as "Skirl's connection check", unless Everything else is unticked.
   ```

7. Send a test alert through Wazuh: a line it takes for a new user added (it adds none), at level 8. It arrives in this topic within a minute:

   ```sh
   echo "$(date '+%b %e %T') $(uname -n) useradd[1]: new user: name=skirl-test, UID=9999, GID=9999, home=/nonexistent, shell=/usr/sbin/nologin" >> /var/ossec/logs/active-responses.log
   ```
<!-- end:steps -->

These are the general version, at level 7: copy yours from the app. The configure step with the example token answers "Not changed", because that is not a real token.

- Run the steps on the Wazuh **manager**, as root: the integration runs there, with the Python that Wazuh's manager comes with, in /var/ossec/framework/python/.
- The app shows the configure step only once there is a token, so a placeholder never ends up in `ossec.conf`.
- In a container without systemd, such as Wazuh's own Docker image, restart the manager with Wazuh's own command instead:

  ```sh
  /var/ossec/bin/wazuh-control restart
  ```

- Skirl's tests run these steps on Wazuh's manager image 4.14.11, sending to Skirl over HTTPS with a certificate only the system's store trusts.
- A second test alert within the topic's **Quiet time** (15 minutes unless changed) of the first does not ring: it is a repeat, and the app shows the two as one row, ×2, as the first one's notification does where the device updates it ([Grouping repeats](topics.md#grouping-repeats)). The connection check does the same.

### The level

**Send alerts from level** picks the lowest Wazuh rule level the manager sends: **3 and up**, **5 and up**, **7 and up** (chosen at first), **10 and up** or **12 and up**. Wazuh's levels run from 0 to 16; 7 and up leaves out routine events, 3 sends almost everything. The level is in the configure step, as `<level>`.

The level also sets the message's priority:

| Rule level | Priority |
|---|---|
| 0 to 3 | 1 Min |
| 4 to 6 | 2 Low |
| 7 to 9 | 3 Default |
| 10 and 11 | 4 High |
| 12 to 16 | 5 Urgent |

The test alert in the last step is level 8: with **10 and up** or **12 and up** it is not sent, so pick **7 and up** or lower while you test.

### Changing it later

To change the level, the address or the token, pick the new values in the app and run the configure step again, then restart the manager. The configure step replaces Skirl's block in `ossec.conf` (every `custom-skirl` block there, if there are several), so running it twice never sends an alert twice.

To set it up again, with your values: **Open your setup** at the top of this page, or the topic's **Send to this topic** tab with **Wazuh** picked. A topic Wazuh already sends to opens there, and says when Wazuh last sent, which revision its files are and, unless they are the current ones, the steps to repeat ([Setting it up again](connecting.md#setting-it-up-again), [After an upgrade](#after-an-upgrade)).

<!-- generated:upgrades -->
## After an upgrade

Wazuh’s files have a revision of their own, a number raised by one when their content changes and only then: the files above are revision 7. An upgrade of Skirl that leaves them as they are asks nothing of the Wazuh side. Each revision is listed with the steps above to repeat on files older than it; installing the current files once covers every revision since theirs.

A topic’s **Send to this topic** tab says which revision the Wazuh files sending to it are and, unless they are the current one, the steps to repeat. Files say their revision from revision 5 on, and the setup check prints it first; older files say nothing, so the tab lists every revision for them.

| Revision | What changed | Repeat |
|---|---|---|
| 7 | The setup check finds the integrator's start in the logs Wazuh rotates each night, so a day after a restart it no longer says Wrong on a working manager, nor tells you to restart it; when no log Wazuh still keeps records that start, it says it cannot tell, and how to be sure. Deliveries work as before, so ossec.conf's block, its token and the running manager are kept: no configure step, no restart. | Steps 1, 2 and 5 |
| 6 | Words only: the comments name Help pages, not files in Skirl's repository, and the refusal of a token with dots says what the Send tab shows now. The files work as before, so ossec.conf's block, its token and the running manager are kept: no configure step, no restart. | Steps 1 and 2 |
| 5 | Each delivery ends within its time however slowly a server answers, no redirect is followed, a plain http:// address to another machine is warned about, and the files tell Skirl which they are. | Steps 1, 2, 5 and 6 |
| 4 | The configure step, run as root, never follows a link in /var/ossec/etc or /var/ossec/logs, and never writes into a file it did not make. | Steps 1 to 6 |
| 3 | Running the configure step again keeps the first copy of ossec.conf, the one from before Skirl. | Steps 1 and 2 |
| 2 | The integration trusts the system's certificates, names a wrong address or token, and replaces Skirl's block in ossec.conf instead of adding another; the two checks are new. | Steps 1 to 6 |
<!-- end:upgrades -->

## Events

| Event | On at first | What it means |
|---|---|---|
| Sign-ins | Yes | Sign-ins that failed or worked, unknown users and brute force: SSH, PAM, su and sudo. |
| File changes | Yes | File integrity monitoring: a file added, changed or deleted, with what changed, the size, the owner and the change itself when Wazuh reports it. |
| Vulnerabilities | Yes | The vulnerability scanner: a CVE in an installed package, with its severity, score, the package and its status. Tapping it opens the CVE's first reference. |
| Malware and rootkits | Yes | Rootcheck, VirusTotal, YARA, rootkit and malware rules. |
| Configuration checks (SCA) | Yes | Failed checks of Wazuh's security configuration assessment, with the fix it suggests, and the scan's score. |
| Everything else | Yes | Every other rule: new users and groups, packages installed, web attacks, the manager starting. The test alert and Skirl's connection check are here too. |

Skirl decides the kind from the rule's groups, trying Vulnerabilities, Malware and rootkits, File changes, Configuration checks and Sign-ins in that order; an alert that is none of them is Everything else.

A new manager's first configuration scan sends each failed check as an alert of its own at level 7: dozens of messages at once. Untick **Configuration checks (SCA)** if you do not want them.

## What a message looks like

The test alert from the last step:

> **New user added to the system.**\
> Agent: wazuh-research\
> Rule 5902, level 8 · syslog, adduser\
> Where: /var/ossec/logs/active-responses.log\
> User: skirl-test
>
> Nov 27 18:19:47 wazuh-research useradd[1]: new user: name=skirl-test, UID=9999, GID=9999, home=/nonexistent, shell=/usr/sbin/nologin
>
> Priority 3 Default · Tags: warning

SSH brute force, from a real manager:

> **sshd: brute force trying to get access to the system. Authentication failed.**\
> Agent: wazuh-research\
> Rule 5763, level 10 · syslog, sshd, authentication_failures\
> Where: /var/log/skirl-test.log\
> User: root\
> From: 192.0.2.88 port 51009
>
> Nov 27 18:16:11 web01 sshd[4609]: Failed password for root from 192.0.2.88 port 51009 ssh2
>
> Priority 4 High · Tags: warning, signin

The tags are `rotating_light` (🚨) from level 12, `warning` (⚠️) from level 7, and the kind of alert (`signin`, `file`, `vulnerability`, `malware`, `sca`), except for Everything else.

## The commands

The integration is two files in `/var/ossec/integrations/`: `custom-skirl` and `custom-skirl.py`. Wazuh runs them for each alert. By hand, as root on the manager, they do three things:

- **--configure** reads an `<integration>` block from the command's input and puts it in `ossec.conf` in place of any `custom-skirl` block there. It is the configure step.
- **--check-setup** prints the files' revision, then checks `ossec.conf` and the manager, and prints one line for each check:

  ```sh
  /var/ossec/integrations/custom-skirl --check-setup
  ```

- **--check-connection** sends a sample alert with the address and token in `ossec.conf`, as the manager would, and says OK or exactly why not:

  ```sh
  /var/ossec/integrations/custom-skirl --check-connection
  ```

The sample alert arrives as "Skirl's connection check from" and the manager's name, at priority 1, under **Everything else**. It is sent whatever level you picked.

## What the checks say

### Check the setup

The first line is the files' revision. Each line after it says what was checked, or starts with `Wrong:`. The last line is `OK`, or `Not ready: fix what is wrong above.` A line that starts with `Warning:` or `Cannot tell` is not counted as wrong.

| Line | What to do |
|---|---|
| `files: revision …` | Nothing: the revision of the files installed, never wrong in itself. The topic's **Send to this topic** tab says whether they are the current ones, and what to repeat if not ([After an upgrade](#after-an-upgrade)). |
| `ossec.conf: one custom-skirl block` | Nothing: this is right. |
| `Wrong: /var/ossec/etc/ossec.conf has no custom-skirl block: run the configure step` | Run the configure step, then restart the manager. |
| `Wrong: /var/ossec/etc/ossec.conf has 2 custom-skirl blocks, so each alert is sent 2 times: run the configure step again` | Run the configure step: it replaces them all with one. |
| `Wrong: cannot read /var/ossec/etc/ossec.conf (Permission denied): run it as root on the Wazuh manager` | Run it as root. |
| `address: https://notify.example.com/wazuh` | Nothing: the address, without what follows `?`. |
| `Warning: the address is plain http:// to 192.0.2.10, so the token and every alert cross the network unencrypted, …` | It works, and it is not counted as wrong; see [Plain http:// to another machine](#plain-http-to-another-machine). |
| `Wrong: <hook_url> …` | The address is wrong: see [The address and the token](#the-address-and-the-token). |
| `Wrong: the address has no ?template=wazuh, so alerts arrive as Wazuh's raw JSON` | Copy the configure step from the app again: its address ends with `?template=wazuh`. |
| `token: a Skirl token` | Nothing: the token looks right. Whether Skirl takes it is what the connection check finds out. |
| `Wrong: <api_key> …` | The token is wrong: see [The address and the token](#the-address-and-the-token). |
| `certificates: /etc/ssl/certs/ca-certificates.crt` | Nothing: the file Skirl's certificate is checked against (for an `https://` address only). |
| `Wrong: no trusted certificates to check Skirl's with: …` | See [Certificates](#certificates). |
| `Wrong: SSL_CERT_FILE is …, which has no certificates to read …` | The file named for the manager does not exist or holds no certificates: see [Certificates](#certificates). |
| `wazuh-integratord: Enabling integration for: 'custom-skirl'` | Nothing: Wazuh's integrator is running, it started the integration when it last started, and `ossec.conf` has not changed since ([Is the integration on?](#is-the-integration-on)). |
| `Cannot tell whether wazuh-integratord enabled custom-skirl: it has run since …, and no log Wazuh still keeps records that start; …` | Not counted as wrong, and the check still ends `OK`: the integrator is running, but Wazuh no longer keeps the log of the day it started, usually because the manager has run for over a month. To be sure, run the connection check, then send the test alert from the last step: if it arrives, all is well. Do not restart the manager for this. |
| `Wrong: wazuh-integratord is not running: restart the manager; if it stops again, /var/ossec/logs/ossec.log says why` | Restart the manager. If the integrator stops again, its lines in `ossec.log` say why. |
| `Wrong: wazuh-integratord did not enable custom-skirl when it last started, at …: restart the manager; …` | Restart the manager. If it says so again, the `ERROR` line after `wazuh-integratord: INFO: Started` in `ossec.log` says why: the integration's files were not in `/var/ossec/integrations/` when it started, for example. |
| `Wrong: wazuh-integratord started … s ago and has not said yet whether it enabled custom-skirl: …` | Wait: after it starts, the integrator waits up to 99 seconds for Wazuh's alerts before it starts any integration. Run the check again in two minutes. |
| `Wrong: ossec.conf changed after wazuh-integratord last started: restart the manager` | Restart the manager, so it reads the new block. |
| `Wrong: cannot read /var/ossec/logs/ossec.log (…)` | Run it as root on the manager. |
| `Wrong: /var/ossec/etc/ossec.conf is a link, where Wazuh installs a file: …` and the other lines of [Files that are not as Wazuh installs them](#files-that-are-not-as-wazuh-installs-them) | The same as for the configure step. |
| `Wrong: /var/ossec/logs/ossec.log is a link, where Wazuh writes its log: …`, `… is not a regular file, …`, and the same for an old log in `/var/ossec/logs/wazuh/` or one of its folders (`… is a link, or not a folder, where Wazuh keeps its old logs: …`) | Someone other than root replaced Wazuh's log. Look at what is there before anything else. |

### Is the integration on?

Wazuh's integrator says whether it started the integration once, when it starts, in `/var/ossec/logs/ossec.log`. Wazuh moves that log aside every night just after midnight, and whenever it reaches 512 MB, into a folder for the month, such as `/var/ossec/logs/wazuh/2026/Dec/`, compressed (`ossec-01.log.gz` for the 1st, then `ossec-01-001.log.gz` and so on), and deletes those after 31 days. So a day after a restart, what the integrator said is in one of those files.

The setup check takes the time the integrator started from the system, not from a log, and reads `ossec.log`, then the old logs of the day it started, the day before and the day after, and no others: only those can hold that start. When `ossec.conf` has changed since that time, the manager has not read the change, whatever the logs say. The check reads at most 256 MB in all, from at most 256 files, and never through a link. With `<log_format>json</log_format>` in `ossec.conf`, it reads `ossec.json` and its old logs the same way.

### Check the connection

| It says | What to do |
|---|---|
| `OK: Skirl took the sample alert (…). It is in the topic, as "Skirl's connection check", unless Everything else is unticked.` | Nothing: the manager reaches Skirl with the token. |
| `Not sent: …` | `ossec.conf` has no block, or more than one, or a wrong address or token: the rest of the line says which. Run the configure step. |
| `Failed: Skirl refused the token (HTTP 401): …` | The token was rotated, revoked or mistyped. Make a new one on the topic's **Send to this topic** tab, run the configure step again and restart the manager. |
| `Failed: Skirl refused the token (HTTP 403): …` | The token may not send to this topic: make one on this topic's tab. |
| `Failed: Skirl wants a token for this topic (HTTP 403): the block has no <api_key>` | Run the configure step with a token. |
| `Failed: HTTP 404: Skirl has no topic at this address` | The address is not a topic's: copy the configure step from the app again. |
| `Failed: HTTP 429` | Too many messages at once: Skirl's rate limits ([Rate limits](rate-limits.md)). |
| `Failed: the certificate of notify.example.com is not trusted (…), checked against …` | See [Certificates](#certificates). |
| `Failed: the secure connection to notify.example.com failed (…)` | The secure connection failed before the certificate was checked; the reason in brackets says why. Check that the address answers HTTPS on that port. |
| `Failed: cannot find the name notify.example.com (DNS)` | The manager cannot look up Skirl's name: fix its DNS, or use an address it can find. |
| `Failed: notify.example.com refused the connection: nothing listens at that address and port` | The address or port is wrong, or Skirl (or its proxy) is not running there. |
| `Failed: notify.example.com did not answer within 10 s` | A firewall drops the connection, or the address is not reachable from the manager. |
| `Failed: notify.example.com did not finish answering within 10 s` | It answered, but too slowly to finish in time: something between the manager and Skirl (a proxy, a captive portal) holds the answer back. Skirl answers at once. |
| `Failed: HTTP 301, a redirect to https://notify.example.com/wazuh: the integration follows none, …` (or 302, 303, 307, 308) | The address answered with another one. The integration never follows it: the alert and the token go to `<hook_url>`'s server and nowhere else. Put Skirl's own address in the configure step (its `https://` one, when a proxy sends plain `http://` there) and run it again. |

The same reasons, from the manager's own deliveries, are in Wazuh's integrations log: see [When nothing arrives](#when-nothing-arrives).

### How long a delivery may take

Wazuh waits for the integration however long it takes, and holds every alert after it until it ends. So each delivery ends 2 seconds before the block's `<timeout>` (10 unless `ossec.conf` sets one, so 8 seconds), and never takes more than 10: from looking up Skirl's name to the last byte of its answer, however slowly a server answers. A delivery that runs out of time is one line in the integrations log, `… did not finish answering within 8 s`, and the next alert goes on. The connection check allows 10 seconds.

### Plain http:// to another machine

An `http://` address to a machine other than the manager itself works: a Skirl on the local network without HTTPS. The token and every alert then cross the network unencrypted, so anyone who can see that traffic can read them and send to the topic with the token. The configure step and the setup check say so in a line that starts with `Warning:`; neither counts it as wrong. When Skirl has an `https://` address, use that one. An address on the manager itself (`localhost`, `127.0.0.1`, `::1`) gets no warning.

### The address and the token

The configure step, the checks and every delivery check `<hook_url>` and `<api_key>` first. Each problem is said the same way everywhere:

| Problem | What to do |
|---|---|
| `<hook_url> is empty`, `is not an address`, `has a space or a character an address never has` | Copy the configure step from the app again. |
| `<hook_url> must start with https:// or http://` | Write the whole address, `https://` included. |
| `<hook_url> has no server name`, `has no topic after the server's name` | The address must be the topic's: `https://notify.example.com/wazuh?template=wazuh`. |
| `<api_key> is empty` | Run the configure step with a token. |
| `<api_key> has dots in it, so it is not a token: …` | Until there is a token, the app shows a box where the configure step goes. Press **New token** (or **Rotate**), then copy the step again. |
| `<api_key> is not a Skirl token (… characters; a token is tk_ and 29 letters and digits): …` | Copy the token again, whole, from the app. |
| `<level> must be a number from 0 to 16` | Only the configure step says this: copy it from the app again. |

The configure step itself starts each refusal with `Not changed:` and leaves `ossec.conf` as it was. It also says `Not changed: the block on stdin is not one with <name>custom-skirl</name>.` when what it was given is not Skirl's block, and `Not changed: cannot read …` or `cannot write …` when it is not run as root on the manager.

### Files that are not as Wazuh installs them

Wazuh lets its own `wazuh` user change what is in `/var/ossec/etc` and `/var/ossec/logs`. The steps run as root there, so the integration never follows a link in them and never writes into a file it did not just make. When a file or folder there is not as Wazuh installs it, the configure step says `Not changed:` and what it found, the setup check says `Wrong:`, the connection check `Not sent:`, and nothing is changed:

| It says | What to do |
|---|---|
| `… /var/ossec/etc/ossec.conf is a link, where Wazuh installs a file: someone other than root may have put it there` | Wazuh never makes it a link. Find out who did before anything else: on a manager, that is a sign the `wazuh` account is not only Wazuh's. |
| `… /var/ossec/etc/ossec.conf.skirl-backup is a link, so not the copy this step makes: …`, `… is not a file root made, …`, `… is not a file, …` | The same: only root makes that copy. Look at it, move it away, then run the step again. |
| `… /var/ossec/etc/ossec.conf has 2 names (hard links), so it may be another file too: …` | Look for its other name and find out who made it; then remove that name. |
| `… /var/ossec/etc/ossec.conf is …, mode …, where Wazuh installs it root:wazuh, mode 660: …` | If you changed its owner or mode yourself, put them back: owner root, group wazuh, mode 660. |
| `… /var/ossec/etc/ossec.conf is not a regular file, …`, `… /var/ossec/etc is a link, or not a folder, …`, `… /var/ossec is …, so someone other than root can change what is in it …` | Not as Wazuh installs it: look at it before anything else. |
| `Not changed: /var/ossec/etc/ossec.conf is not UTF-8 text.` | Something wrote other bytes into it; Wazuh's own configuration is plain text. |

## Certificates

For an `https://` address, the integration checks Skirl's certificate, and never turns that check off. Wazuh's Python does not look for certificates where Linux systems keep them, so the integration uses the file named by `SSL_CERT_FILE` when that is set for the manager; else the first of these files that exists; else the certificates that come with Wazuh's Python, if it has them.

| File | Systems |
|---|---|
| `/etc/ssl/certs/ca-certificates.crt` | Debian, Ubuntu; on Fedora and Amazon Linux 2023 it is a link to `tls-ca-bundle.pem`, below |
| `/etc/pki/tls/certs/ca-bundle.crt` | Red Hat 7 to 10, CentOS 7 and Stream 10, Rocky, Alma, Oracle, Fedora, Amazon Linux 2 and 2023 |
| `/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem` | what the one above links to |
| `/etc/ssl/ca-bundle.pem` | SUSE Linux Enterprise 15, openSUSE Leap 15 |
| `/var/lib/ca-certificates/ca-bundle.pem` | what the one above links to |

The setup check names the one it found. These files hold the certificates the system trusts, with those you added yourself. So when Skirl's certificate comes from your own authority, add that authority to the system's store, and the integration trusts it too. On Red Hat and its relatives, put its certificate in `/etc/pki/ca-trust/source/anchors/` and run:

```sh
update-ca-trust
```

On Debian and Ubuntu the same is done with `update-ca-certificates` and `/usr/local/share/ca-certificates/`.

To name a file yourself, set `SSL_CERT_FILE` for the manager. Open its service settings:

```sh
systemctl edit wazuh-manager
```

and add, with your file's path:

```ini
[Service]
Environment=SSL_CERT_FILE=/path/to/bundle
```

Then restart the manager.

## The copy of ossec.conf

The first time the configure step changes `ossec.conf`, it keeps the file as it was in `/var/ossec/etc/ossec.conf.skirl-backup`. Later runs leave that copy alone and say so ("as it was before Skirl first changed it: …, kept"), so it is always your `ossec.conf` from before Skirl, never one with Skirl's block in it.

The configure step writes a new `ossec.conf` beside the old one, with the same owner, group and mode, and puts it in the old one's place in one step, so the manager never reads half a file. It takes out any `custom-skirl` block, adds Skirl's at the end in an `<ossec_config>` of its own, and changes nothing else. The copy has the old file's group and mode, and is root's. Both are files the step makes itself: it never writes into a file that was already there, so a link someone else put in `/var/ossec/etc` cannot send what root writes elsewhere ([Files that are not as Wazuh installs them](#files-that-are-not-as-wazuh-installs-them)).

## Removing it

Delete the `<integration>` block whose `<name>` is `custom-skirl` from `/var/ossec/etc/ossec.conf`, with the `<ossec_config>` around it, and restart the manager. If nothing else in `ossec.conf` changed since Skirl's first configure step, putting the copy back does the same. Move it there rather than copy it: moving puts the copy in place of whatever is at `ossec.conf`, a link included, where copying would write through a link to wherever it points:

```sh
mv -T /var/ossec/etc/ossec.conf.skirl-backup /var/ossec/etc/ossec.conf
```

Then remove the integration's two files:

```sh
rm /var/ossec/integrations/custom-skirl /var/ossec/integrations/custom-skirl.py
```

## When nothing arrives

1. **Run the setup check**, and fix each `Wrong:` line ([Check the setup](#check-the-setup)).
2. **Run the connection check.** `OK` means the manager reaches Skirl with the token, so the problem is which alerts Wazuh sends ([Check the connection](#check-the-connection)).
3. **The alert is under the level you picked.** Wazuh sends only alerts from that level up; the test alert is level 8.
4. **Its kind is unticked.** The test alert and the connection check are **Everything else**; Skirl answers OK and drops them when that is unticked.
5. **Look at Wazuh's integrations log.** Each alert the manager could not deliver is one line there, starting with `custom-skirl:`, with the same reasons as the checks:

```sh
tail -n 20 /var/ossec/logs/integrations.log
```

| Line | What it means |
|---|---|
| `custom-skirl: could not post alert … (rule …) to …: …` | The alert did not reach Skirl; the end of the line says why, as in [Check the connection](#check-the-connection). |
| `custom-skirl: not sent: in ossec.conf, the …` | The address or token in `ossec.conf` is wrong: [The address and the token](#the-address-and-the-token). |
| `custom-skirl: could not read the alert …: … (is <alert_format>json</alert_format> set?)` | The block lacks `<alert_format>json</alert_format>`: run the configure step again. |
| `custom-skirl: needs the alert file and <hook_url> (check the <integration> block in ossec.conf)` | The block has no `<hook_url>`: run the configure step again. |
| `custom-skirl: Wazuh's Python is not at /var/ossec/framework/python/bin/python3` | This is not a Wazuh manager, or not a complete one: the integration runs only on the manager. |

The integration never writes the token, or the address's query, in any log. More on the address, the token and the network in general: [A sender gets no message through](troubleshooting.md#a-sender-gets-no-message-through).
