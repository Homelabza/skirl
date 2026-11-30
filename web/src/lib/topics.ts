// SPDX-License-Identifier: AGPL-3.0-only

import type { Topic } from '../api/types.ts'

export const VISIBILITY: Record<Topic['visibility'], string> = {
  private: 'Private',
  public_read: 'Anyone can read',
  public_write: 'Anyone can send',
  public: 'Public',
}
