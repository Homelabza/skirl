// SPDX-License-Identifier: AGPL-3.0-only

import { Link } from 'react-router'
import { type HelpPage, helpHref } from '../help/pages.ts'

/**
 * "Learn more": a link to a help page and heading, after the sentence it
 * explains. Every link from the app into Help reads "Learn more" and says
 * nothing else (tools/wording.test.ts), so it takes no text of its own; one
 * block never has two, and the page's own text, its header's included, has
 * one at most (e2e/layoutChecks.ts). Write page and heading as
 * literals: tools/help.test.ts finds every use and fails when one names a
 * page or heading that does not exist.
 */
export function LearnMore({ page, heading }: { page: HelpPage; heading?: string }) {
  return (
    <Link className="learn-more" to={helpHref(page, heading)}>
      Learn more
    </Link>
  )
}
