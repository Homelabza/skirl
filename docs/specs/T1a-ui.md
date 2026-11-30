# Skirl — T1a-ui build spec (layout fixes from the owner's second look)

The owner ran `1.0.0-test2` (main as the T1a round left it) on 2026-11-27. It is faster and he likes it. Four screens are laid out badly; one of them is broken. This is a small layout-only work order, to be done before T1b.

For one Claude Code session. Read `docs/SPEC.md`, `docs/design/` and this file. Branch `t1a-ui`, one PR. No behaviour, API or wording changes beyond what is listed.

## What he saw
| # | Screen | His words | What is wrong |
|---|---|---|---|
| 1 | Admin → Settings | "I don't like the layout, all these long strings. Rather have the titles showing and when selecting a title you go in another page with those settings." | Five sections side by side in five narrow columns; Rate limits alone is twelve fields tall. |
| 2 | Admin → Templates | "What the hell is going on on the left side of the screen? How is any user able to read this?" | Broken. `.tpl-page` is a two-column grid (`240px 1fr`, `web/src/styles/templates.css`). T1a added the intro paragraph as a first child of that grid, so the intro took the 240 px column, the list took the wide one, and the editor dropped into the 240 px column on the next row: every field is about 110 px wide, the "How templates work" panel spills out of its box one word per line, and the "Events a sender can choose" rows show empty boxes. |
| 3 | Sidebar | "I don't like the spacing" (the topic list, Help, Admin) | The topic row, Help and Admin sit at different indents and with gaps unlike Inbox/Urgent above them. |
| 4 | Connect a system | "Too close to the side bar" | The page's body starts hard against the sidebar; only its header has the page padding. |

## 1. Settings as a list of sections
- `/admin/settings` becomes a list: one row per section with its title, one line saying what it holds, and a short summary of the current values ("Keep 30 days · Private · people may create topics"; "15 MB a file · 5 GB in all · kept 168 hours"; "72 hours"; "Off"; "On" or "Off (--no-rate-limit)"). The whole row is the link.
- Each section is its own page: `/admin/settings/topics-and-people`, `/attachments`, `/scheduled`, `/pictures`, `/rate-limits`. One column, fields no wider than about 420 px, one Save at the foot, a "Settings" link back at the top. A setting fixed at start still says where it was fixed.
- Rate limits gets sub-headings (Signed out, Signed in, New topics, Sign-in attempts) instead of one run of twelve fields.
- Leaving a page with unsaved changes asks first.
- "The public address and the proxy" is a sixth row that goes to Diagnostics, as the sentence at the top does today.
- Live updates (T1a section 3) keep working on the list and on each page. The "Learn more" links stay.
- Look at the signed-in user's own Settings page: if it has more than three sections on one screen, give it the same list-then-page shape; say in the report what you did and why.

## 2. Templates
- The intro paragraph goes above the layout, full width, never inside the two-column grid.
- `/admin/templates` shows the intro and the two lists ("This server's" with "New template", "Built in"), in one readable column.
- Picking a template opens it on its own page, `/admin/templates/<name>` (and `/admin/templates/new?from=<sample>`), with a link back. On that page: the fields in a main column at least 520 px wide on a desktop; the preview and "How templates work" beside it in a second column at least 320 px wide, dropping below the fields on a narrower window. The help panel can be folded away and remembers that.
- Every multi-line field shows at least four lines and grows with its content. No field, label or checkbox row may be clipped or empty-looking at any width: the "Events a sender can choose" rows must show the event's id and its label in full, read-only or not.
- A built-in template opens read-only with "Customise", as now.

## 3. Sidebar
One rhythm for every row: the same height, the same left indent for the text, the same gap. Inbox and Urgent; then the Topics heading with "+ New topic", "Connect a system", and the topics; then Help and Admin together, set apart from the topics by the same gap that separates Urgent from Topics, not floating at odd distances. The current topic's highlight lines up with the highlight on Inbox. Check with 0, 1 and 30 topics, and with the list scrolling, in both themes and at phone width.

## 4. Page padding
Every page's body starts at the same left edge as its title and keeps the same right margin. Fix `/connect`, then check every route in `web/src/router.tsx` for the same fault and fix any you find; list them in the report.

## 5. Tests so this cannot come back
A layout test (Playwright) that visits every route, at 1280, 1440 and 1920 wide and at phone width, in both themes, and fails when:
- any element scrolls sideways or has content wider than itself (the spilled help panel);
- a text field, textarea or select is narrower than 160 px on a desktop;
- the page body's left edge differs from the page title's by more than 1 px;
- two sidebar rows of the same kind differ in height or text indent.

For Templates it opens a built-in and a new template and runs the same checks. Update the visual snapshots and the mockups in `docs/design/mockups/` for the four screens. Run axe on the new pages.

## Out of scope
Anything in T1b or T1c. New settings. Restyling pages he did not mention, beyond the padding check in section 4.

## Acceptance
- The four screens in the table match sections 1 to 4, in dark and light, on a desktop and a phone.
- The layout test fails on main before this round for Templates and `/connect`, and passes on the branch.
- Every old address still works: `/admin/settings` and `/admin/templates` open the lists; nothing else moved.

## Report back
What changed per screen; the routes where you found the padding fault; what you did with the user's own Settings; anything the layout test caught that is not in this spec; anything here that turned out wrong.
