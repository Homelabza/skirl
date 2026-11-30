# SPDX-License-Identifier: AGPL-3.0-only
"""Home Assistant's ntfy integration against Skirl, through aiontfy.

The calls Home Assistant 2026.11.3 makes (homeassistant/components/ntfy,
requirements aiontfy==0.8.6), in its order:

  config_flow.py  async_step_user   Ntfy(url, session, username, password)
                                    account(); generate_token("Home Assistant")
                                    unless the account is "*"
  __init__.py     async_setup_entry Ntfy(url, session, token=token); account()
  coordinator.py  first refreshes   account(); version(), where a 401 or 404
                                    means "not shown" and anything else stops
                                    the setup
  event.py        the topic entity  subscribe([topic], callback, None filters):
                                    can_subscribe (GET /<topic>/auth), then
                                    the WebSocket /<topic>/ws
  notify.py       send_message      publish(Message(topic=topic, title=...,
                                    message=...))

Usage: home_assistant.py URL USERNAME TOPIC TITLE MESSAGE, with the password
in HA_PASSWORD. Prints one JSON line; never the password or the token.
"""

import asyncio
import json
import os
import sys

import aiohttp
from aiontfy import Message, Ntfy
from aiontfy.types import Event
from aiontfy.exceptions import NtfyNotFoundPageError, NtfyUnauthorizedAuthenticationError


async def until(flag: asyncio.Event, sub: asyncio.Task, what: str) -> None:
    """Waits for flag; a subscription that ends first raises its error."""
    waiter = asyncio.create_task(flag.wait())
    done, _ = await asyncio.wait({sub, waiter}, timeout=15, return_when=asyncio.FIRST_COMPLETED)
    waiter.cancel()
    if sub in done:
        sub.result()
        raise SystemExit("the subscription ended: " + what)
    if not flag.is_set():
        raise SystemExit(what)


async def main(url: str, username: str, topic: str, title: str, message: str) -> dict:
    password = os.environ["HA_PASSWORD"]
    # async_get_clientsession(hass, verify_ssl=True): certificates checked.
    async with aiohttp.ClientSession() as session:
        # config_flow.py, async_step_user.
        ntfy = Ntfy(url, session, username, password)
        account = await ntfy.account()
        if account.username == "*":
            raise SystemExit("signed in as anonymous")
        token = (await ntfy.generate_token("Home Assistant")).token

        # __init__.py, async_setup_entry; then the coordinators' first refresh.
        ntfy = Ntfy(url, session, token=token)
        await ntfy.account()
        account = await ntfy.account()
        try:
            version = (await ntfy.version()).version
        except (NtfyUnauthorizedAuthenticationError, NtfyNotFoundPageError):
            version = None

        # event.py: the topic's event entity subscribes. The callback sees
        # every event; "open" says the subscription is in place.
        opened, got = asyncio.Event(), asyncio.Event()
        received: list = []

        def on_event(n) -> None:
            if n.event == Event.OPEN:
                opened.set()
            elif n.event == Event.MESSAGE:
                received.append({"title": n.title, "message": n.message, "topic": n.topic})
                got.set()

        sub = asyncio.create_task(ntfy.subscribe(topics=[topic], callback=on_event, title=None, message=None, priority=None, tags=None))
        await until(opened, sub, "the subscription did not open")

        # notify.py, send_message.
        await ntfy.publish(Message(topic=topic, title=title, message=message))
        await until(got, sub, "the message did not arrive on the subscription")
        sub.cancel()
        return {
            "account": account.username,
            "role": str(account.role.value if hasattr(account.role, "value") else account.role),
            "version": version,
            "received": received,
        }


if __name__ == "__main__":
    out = asyncio.run(main(*sys.argv[1:6]))
    print(json.dumps(out))
