# Webhook payload corpus

Real webhook bodies for testing a generic "any JSON to a readable message" template. Every file is
`{tool, kind, source, retrieved, note, content_type, body | body_text}`; `note` lists every change made to the
original. Nothing here was taken from ntfy's code or docs. Retrieved 2026-11-27.

Trust levels used below:

- **captured**: a real body recorded from the tool running in Docker.
- **verbatim**: the documented example, unchanged except for the personal data listed in `note`.
- **documented template + filled**: the tool documents a body template with placeholders; the placeholders were filled with realistic values the way the source code fills them.
- **reconstructed from source**: no documented example; the body was built by following the tool's source code at the named tag.
- **reconstructed from field list**: only a field table is documented; the field names are exact but all values are invented.
- **composed**: two documented examples were joined together, or a documented example was changed to show the other state.

| File | Tool | Kind | Source | Trust |
|---|---|---|---|---|
| uptime-kuma-down.json | Uptime Kuma 2.5.12 | monitor down | https://github.com/louislam/uptime-kuma/blob/2.5.12/server/notification-providers/webhook.js | captured by running git tag `2.5.12` (commit 5aa5dec) from source with node, because the Docker pull hung; only the host:port in `monitor.url` was changed |
| uptime-kuma-up.json | Uptime Kuma 2.5.12 | monitor up | same | captured the same way |
| proxmox-ve-backup-failed.json | Proxmox VE 8.x | backup failed | https://pve.proxmox.com/pve-docs/chapter-notifications.html (Webhook > Examples > Slack) | documented template + filled: the Slack example body is verbatim; the `{{ message }}` text was rendered from the vzdump template in pve-manager `stable-8` with invented guests and logs |
| proxmox-ve-backup-successful.json | Proxmox VE 8.x | backup successful | https://pve.proxmox.com/pve-docs/chapter-notifications.html (Webhook > Examples > Discord) | documented template + filled: the Discord example body is verbatim; the message was rendered the same way |
| home-assistant-rest-post-json.json | Home Assistant | RESTful notify, POST_JSON | https://www.home-assistant.io/integrations/notify.rest/ + core `2026.11.3` rest/notify.py | reconstructed from source at tag `2026.11.3` |
| home-assistant-rest-post-form.json | Home Assistant | RESTful notify, POST (form) | same | reconstructed from source at tag `2026.11.3` (form-encoded `body_text`) |
| sonarr-health.json | Sonarr 4.0.20.3014 | Health | https://github.com/Sonarr/Sonarr/tree/v4.0.20.3014/src/NzbDrone.Core/Notifications/Webhook | captured from ghcr.io/hotio/sonarr:release-4.0.20.3014, unmodified |
| sonarr-healthrestored.json | Sonarr 4.0.20.3014 | HealthRestored | same | captured, unmodified |
| sonarr-test.json | Sonarr 4.0.20.3014 | Test (connection Test button) | same | captured, unmodified |
| jellyseerr-media-pending.json | Jellyseerr (Seerr) | MEDIA_PENDING | https://github.com/seerr-team/seerr/blob/v3.5.2/server/lib/settings/index.ts (default jsonPayload) + https://docs.seerr.dev/using-seerr/notifications/webhook | documented template + filled: the default payload from source `v3.5.2`, rendered the way webhook.ts renders it (keeps the real unreplaced `{{requestedBy_settings_discordId}}` quirk) |
| jellyseerr-media-available.json | Jellyseerr (Seerr) | MEDIA_AVAILABLE | same | documented template + filled, same method |
| truenas-alert-new.json | TrueNAS (Slack alert service) | new alert | https://github.com/truenas/middleware/blob/TS-25.10.8/src/middlewared/middlewared/alert/service/slack.py | reconstructed from source at `TS-25.10.8`: the format_alerts logic and html2text were run locally |
| truenas-alert-cleared.json | TrueNAS (Slack alert service) | alert cleared | same | reconstructed from source at `TS-25.10.8` |
| healthchecks-down.json | Healthchecks.io | check down | https://github.com/healthchecks/healthchecks/blob/v5.0.3/hc/integrations/webhook/templates/webhook_form.html ($JSON example) + https://healthchecks.io/docs/api/#get-check | documented template + filled: the documented `{"now": "$NOW", "check": $JSON}` body, with the documented check example as `$JSON`, SITE_ROOT and PING_ENDPOINT filled in |
| healthchecks-up.json | Healthchecks.io | check up | same | documented template + filled; status, ping count and ping times changed to the up state |
| netdata-alert-critical.json | Netdata Cloud | alert critical | https://learn.netdata.cloud/docs/alerts-&-notifications/notifications/centralized-cloud-notifications/webhook | reconstructed from field list (no official example; values invented) |
| netdata-alert-clear.json | Netdata Cloud | alert clear | same | reconstructed from field list |
| netdata-reachability-unreachable.json | Netdata Cloud | reachability unreachable | same | reconstructed from field list |
| zabbix-problem.json | Zabbix 7.0 | problem | https://www.zabbix.com/documentation/7.0/en/manual/config/notifications/media/webhook/webhook_examples (Slack webhook (custom)) | documented template + filled: the documented script with the documented default parameters, and the default Problem message template from `7.0.32` CMediatypeHelper.php |
| zabbix-resolved.json | Zabbix 7.0 | problem recovery | same | documented template + filled, using the default Problem recovery template |
| sentry-issue-created.json | Sentry | issue.created | https://docs.sentry.io/integrations/integration-platform/webhooks/issues/ (Payload) | verbatim |
| sentry-metric-alert-resolved.json | Sentry | metric_alert resolved | https://docs.sentry.io/integrations/integration-platform/webhooks/metric-alerts/ (Payload) | verbatim |
| stripe-invoice-payment-failed.json | Stripe | invoice.payment_failed | https://docs.stripe.com/api/events/object + https://docs.stripe.com/api/invoices/object | composed: the Event example with the Invoice example as `data.object` and `type` changed; values are not coherent with a failed payment |
| tailscale-batch.json | Tailscale | 9-event batch | https://tailscale.com/kb/1213/webhooks (Events payload) | verbatim |
| tailscale-nodeNeedsApproval.json | Tailscale | nodeNeedsApproval | same | verbatim element, cut to a single-element array |
| docker-hub-push.json | Docker Hub | image push | https://docs.docker.com/docker-hub/repos/manage/webhooks/ (Example webhook payload) | verbatim (the username was replaced) |
| gatus-triggered.json | Gatus (substitute for Portainer) | alert triggered | https://github.com/TwiN/gatus/blob/v5.38.0/README.md (Configuring custom alerts) | documented template + filled per custom.go `v5.38.0` |
| gatus-resolved.json | Gatus | alert resolved | same | documented template + filled |
| pagerduty-incident-priority-updated.json | PagerDuty V3 (substitute for Synology) | incident.priority_updated | https://docs.pagerduty.com/developer/webhooks-overview (Webhook Payload) | verbatim |
| cloudflare-health-check-unhealthy.json | Cloudflare Notifications (extra) | origin health check START | https://developers.cloudflare.com/notifications/reference/webhook-payload-schema/ (Origin health check) | documented example with its `"string"`/`0` placeholders in `data` filled |
| cloudflare-health-check-healthy.json | Cloudflare Notifications | origin health check END | same | composed: the END state is not shown in the docs |
| watchtower-update-report.json | Watchtower via Shoutrrr generic (extra) | update report | https://github.com/containrrr/watchtower/blob/v1.7.1/pkg/notifications/common_templates.go + https://github.com/containrrr/shoutrrr/blob/v0.8.0/pkg/services/generic/generic.go | reconstructed from source at `v1.7.1` / `v0.8.0`: a plain-text body sent with `Content-Type: application/json` |

## Requested tools that are not in the corpus

- **Portainer.** Portainer CE sends no outgoing webhooks. Its "webhooks" are incoming URLs that trigger a redeploy of a container, service or stack. Portainer Business Edition 2.33+ has an Alerting feature that can notify a "Webhook" channel (https://docs.portainer.io/user/alerting.md). It is built on an internal alert manager with silences and matchers, but the payload is not documented and the code is closed. Replaced by **Gatus**.
- **Synology DSM.** Synology documents only the mechanism, not a body (https://kb.synology.com/en-global/DSM/help/DSM/AdminCenter/system_notification_webhook?version=7, section "Custom"). For `application/json`, "you will see a parameter template provided by the system with the value @@TEXT@@ which will be replaced with event messages. You may modify the field name". The field name and the message wording are not documented. Users report the default as `{"text": "@@TEXT@@"}`, the placeholders `@@PREFIX@@`/`@@TEXT@@` (and `@@FULLTEXT@@`), and that unescaped newlines in the text can make the JSON invalid. Replaced by **PagerDuty V3**.
