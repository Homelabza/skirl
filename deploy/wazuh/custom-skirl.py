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
