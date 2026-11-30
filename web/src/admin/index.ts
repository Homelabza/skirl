// SPDX-License-Identifier: AGPL-3.0-only

// The admin console's sections: one chunk, loaded when an admin opens it
// (router.tsx), so members never download it.
export { AdminNotFound } from './AdminNotFound.tsx'
export { AdminSettings, AdminSettingsSection } from './AdminSettings.tsx'
export { AdminTemplate, AdminTemplates } from './AdminTemplates.tsx'
export { AdminTokens } from './AdminTokens.tsx'
export { AdminTopics } from './AdminTopics.tsx'
export { DeliveryLog } from './DeliveryLog.tsx'
export { Overview } from './Overview.tsx'
export { People } from './People.tsx'
export { Diagnostics } from '../routes/Diagnostics.tsx'
export { AdminShell } from '../routes/AdminShell.tsx'
