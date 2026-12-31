# All commands

Every command in one table, generated from the command tree. Search this page for a word, then follow the link for the arguments, flags and examples.

```
proton <app> <collection> <verb> [TARGET...] [--flags]
```

Where a command shows `REF`, pass a full ID, the eight-character short ID a list printed, or something you already know: a subject, a name, a path, an email address. See [Naming what to act on](../using/naming.md).

| Command | What it does |
| --- | --- |
| [`proton account delete`](../account/account.md#delete) | Delete the account and everything in it |
| [`proton account export`](../account/account.md#export) | Write a copy of the account to a directory |
| [`proton account get`](../account/account.md#get) | Show the account, its storage and this machine's session |
| [`proton account login`](../account/account.md#login) | Sign in and save the session for this profile |
| [`proton account logout`](../account/account.md#logout) | Sign out, ending the session at Proton |
| [`proton account breaches disable`](../account/breaches.md#disable) | Turn Dark Web Monitoring off |
| [`proton account breaches enable`](../account/breaches.md#enable) | Turn Dark Web Monitoring on |
| [`proton account breaches get`](../account/breaches.md#get) | Show one breach, and what it exposed |
| [`proton account breaches list`](../account/breaches.md#list) | List the breaches Proton found your addresses in |
| [`proton account breaches reopen`](../account/breaches.md#reopen) | Mark resolved breaches as open again |
| [`proton account breaches resolve`](../account/breaches.md#resolve) | Mark breaches as resolved |
| [`proton account keys create`](../account/keys.md#create) | Generate a key for an address |
| [`proton account keys delete`](../account/keys.md#delete) | Delete keys of an address |
| [`proton account keys export`](../account/keys.md#export) | Write keys out to files |
| [`proton account keys get`](../account/keys.md#get) | Show one key and what it is used for |
| [`proton account keys import`](../account/keys.md#import) | Add keys to an address from files |
| [`proton account keys list`](../account/keys.md#list) | List the keys of the account and its addresses |
| [`proton account keys reactivate`](../account/keys.md#reactivate) | Bring back the keys a password reset locked |
| [`proton account keys update`](../account/keys.md#update) | Make a key primary, or mark it obsolete or compromised |
| [`proton account profiles delete`](../account/profiles.md#delete) | Remove a profile and everything it keeps on this machine |
| [`proton account profiles list`](../account/profiles.md#list) | List the profiles with a saved session |
| [`proton account security-log delete`](../account/security-log.md#delete) | Remove every event the log holds |
| [`proton account security-log disable`](../account/security-log.md#disable) | Stop recording sign-ins and credential changes |
| [`proton account security-log enable`](../account/security-log.md#enable) | Record sign-ins and credential changes |
| [`proton account security-log get`](../account/security-log.md#get) | Show what is being recorded, and how much of it there is |
| [`proton account security-log list`](../account/security-log.md#list) | List what Proton recorded, newest first |
| [`proton account sessions create`](../account/sessions.md#create) | Sign another device in from this one |
| [`proton account sessions list`](../account/sessions.md#list) | List every signed-in session |
| [`proton account sessions revoke`](../account/sessions.md#revoke) | Invalidate sessions at Proton |
| [`proton account settings emergency-access access`](../account/settings.md#emergency-access-access) | Sign in to an account whose emergency access is open |
| [`proton account settings emergency-access add`](../account/settings.md#emergency-access-add) | Let somebody into your account in an emergency |
| [`proton account settings emergency-access cancel`](../account/settings.md#emergency-access-cancel) | Take back a request in flight |
| [`proton account settings emergency-access get`](../account/settings.md#emergency-access-get) | Show one emergency access |
| [`proton account settings emergency-access grant`](../account/settings.md#emergency-access-grant) | Let a pending request in now, without the wait |
| [`proton account settings emergency-access list`](../account/settings.md#emergency-access-list) | List the people you let into your account |
| [`proton account settings emergency-access remove`](../account/settings.md#emergency-access-remove) | Remove an emergency contact |
| [`proton account settings emergency-access request`](../account/settings.md#emergency-access-request) | Start the wait to get into an account that granted you access |
| [`proton account settings emergency-access update`](../account/settings.md#emergency-access-update) | Change how long an emergency contact waits |
| [`proton account settings get`](../account/settings.md#get) | Show the account settings now in effect |
| [`proton account settings list`](../account/settings.md#list) | List the account settings that can be changed |
| [`proton account settings notifications disable`](../account/settings.md#notifications-disable) | Stop emails or notices Proton sends you |
| [`proton account settings notifications enable`](../account/settings.md#notifications-enable) | Have Proton send you emails or notices |
| [`proton account settings notifications list`](../account/settings.md#notifications-list) | List what Proton sends you, and what is on |
| [`proton account settings password set`](../account/settings.md#password-set) | Change your password |
| [`proton account settings recovery-contacts add`](../account/settings.md#recovery-contacts-add) | Let somebody help you recover your account |
| [`proton account settings recovery-contacts get`](../account/settings.md#recovery-contacts-get) | Show one recovery contact |
| [`proton account settings recovery-contacts list`](../account/settings.md#recovery-contacts-list) | List the people who can help you recover |
| [`proton account settings recovery-contacts remove`](../account/settings.md#recovery-contacts-remove) | Remove a recovery contact |
| [`proton account settings recovery-email disable`](../account/settings.md#recovery-email-disable) | Stop allowing password resets by email |
| [`proton account settings recovery-email enable`](../account/settings.md#recovery-email-enable) | Allow password resets by email |
| [`proton account settings recovery-email get`](../account/settings.md#recovery-email-get) | Show the recovery address and what it may do |
| [`proton account settings recovery-email set`](../account/settings.md#recovery-email-set) | Set the recovery address |
| [`proton account settings recovery-email verify`](../account/settings.md#recovery-email-verify) | Send a verification email to the recovery address |
| [`proton account settings recovery-phone disable`](../account/settings.md#recovery-phone-disable) | Stop allowing password resets by SMS |
| [`proton account settings recovery-phone enable`](../account/settings.md#recovery-phone-enable) | Allow password resets by SMS |
| [`proton account settings recovery-phone get`](../account/settings.md#recovery-phone-get) | Show the recovery number and what it may do |
| [`proton account settings recovery-phone set`](../account/settings.md#recovery-phone-set) | Set the recovery number |
| [`proton account settings recovery-phone verify`](../account/settings.md#recovery-phone-verify) | Confirm the recovery number with a code sent by SMS |
| [`proton account settings recovery-phrase disable`](../account/settings.md#recovery-phrase-disable) | Remove the recovery phrase |
| [`proton account settings recovery-phrase get`](../account/settings.md#recovery-phrase-get) | Show whether a recovery phrase is set |
| [`proton account settings recovery-phrase set`](../account/settings.md#recovery-phrase-set) | Make a recovery phrase and print it |
| [`proton account settings second-password disable`](../account/settings.md#second-password-disable) | Leave two-password mode |
| [`proton account settings second-password enable`](../account/settings.md#second-password-enable) | Lock your keys with a second password |
| [`proton account settings second-password get`](../account/settings.md#second-password-get) | Show whether this account uses two-password mode |
| [`proton account settings second-password set`](../account/settings.md#second-password-set) | Change your second password |
| [`proton account settings security-keys create`](../account/settings.md#security-keys-create) | Register a security key with the account |
| [`proton account settings security-keys delete`](../account/settings.md#security-keys-delete) | Remove a security key from the account |
| [`proton account settings security-keys list`](../account/settings.md#security-keys-list) | List the security keys registered with the account |
| [`proton account settings security-keys update`](../account/settings.md#security-keys-update) | Rename a security key |
| [`proton account settings sentinel disable`](../account/settings.md#sentinel-disable) | Turn Proton Sentinel off |
| [`proton account settings sentinel enable`](../account/settings.md#sentinel-enable) | Turn Proton Sentinel on |
| [`proton account settings sentinel get`](../account/settings.md#sentinel-get) | Show whether Proton Sentinel is on |
| [`proton account settings set`](../account/settings.md#set) | Change one account setting |
| [`proton account settings two-factor disable`](../account/settings.md#two-factor-disable) | Stop asking for an authenticator app code |
| [`proton account settings two-factor enable`](../account/settings.md#two-factor-enable) | Ask for an authenticator app code at every sign-in |
| [`proton account settings two-factor generate`](../account/settings.md#two-factor-generate) | Make a two-factor secret for an authenticator app |
| [`proton account settings two-factor get`](../account/settings.md#two-factor-get) | Show what this account is asked for at sign-in |
| [`proton api`](../api/api.md) | Send a raw authenticated request to the Proton API |
| [`proton calendar booking-pages create`](../calendar/booking-pages.md#create) | Make a booking page and print its link |
| [`proton calendar booking-pages delete`](../calendar/booking-pages.md#delete) | Delete booking pages |
| [`proton calendar booking-pages get`](../calendar/booking-pages.md#get) | Show one booking page, link and all |
| [`proton calendar booking-pages list`](../calendar/booking-pages.md#list) | List your booking pages |
| [`proton calendar booking-pages update`](../calendar/booking-pages.md#update) | Change what a booking page offers |
| [`proton calendar busy-times list`](../calendar/busy-times.md#list) | List when people are busy in a date range |
| [`proton calendar events create`](../calendar/events.md#create) | Create an event |
| [`proton calendar events delete`](../calendar/events.md#delete) | Delete events |
| [`proton calendar events export`](../calendar/events.md#export) | Write events out as an .ics file |
| [`proton calendar events get`](../calendar/events.md#get) | Show one event, decrypted |
| [`proton calendar events import`](../calendar/events.md#import) | Read events in from an .ics file |
| [`proton calendar events list`](../calendar/events.md#list) | List events in a date range |
| [`proton calendar events respond`](../calendar/events.md#respond) | Answer an invitation, telling the organizer |
| [`proton calendar events update`](../calendar/events.md#update) | Change an event's title, time, location, description or recurrence |
| [`proton calendar invitations accept`](../calendar/invitations.md#accept) | Take a calendar somebody offered you |
| [`proton calendar invitations decline`](../calendar/invitations.md#decline) | Turn down a calendar somebody offered you |
| [`proton calendar invitations list`](../calendar/invitations.md#list) | List calendars other people have offered you |
| [`proton calendar reminders list`](../calendar/reminders.md#list) | List the reminders due in a date range |
| [`proton calendar reminders watch`](../calendar/reminders.md#watch) | Print each reminder as it comes due |
| [`proton calendar settings calendars create`](../calendar/settings.md#calendars-create) | Create a calendar, subscribe to one, or add public holidays |
| [`proton calendar settings calendars delete`](../calendar/settings.md#calendars-delete) | Delete calendars, and every event in them |
| [`proton calendar settings calendars get`](../calendar/settings.md#calendars-get) | Show one calendar, with the defaults it gives new events |
| [`proton calendar settings calendars leave`](../calendar/settings.md#calendars-leave) | Leave calendars somebody shared with you |
| [`proton calendar settings calendars list`](../calendar/settings.md#calendars-list) | List your calendars |
| [`proton calendar settings calendars share add`](../calendar/settings.md#calendars-share-add) | Give somebody a calendar |
| [`proton calendar settings calendars share get`](../calendar/settings.md#calendars-share-get) | Show who has a calendar |
| [`proton calendar settings calendars share remove`](../calendar/settings.md#calendars-share-remove) | Take somebody's access to a calendar away |
| [`proton calendar settings calendars share update`](../calendar/settings.md#calendars-share-update) | Change what somebody may do with a calendar |
| [`proton calendar settings calendars update`](../calendar/settings.md#calendars-update) | Rename or recolor a calendar, or change what it gives new events |
| [`proton calendar settings get`](../calendar/settings.md#get) | Show the calendar settings now in effect |
| [`proton calendar settings holidays list`](../calendar/settings.md#holidays-list) | List the public holidays calendars you can add |
| [`proton calendar settings links create`](../calendar/settings.md#links-create) | Publish a calendar as a link anyone can follow |
| [`proton calendar settings links get`](../calendar/settings.md#links-get) | Show one link, URL and all |
| [`proton calendar settings links list`](../calendar/settings.md#links-list) | List the links you have published |
| [`proton calendar settings links revoke`](../calendar/settings.md#links-revoke) | Stop a link working |
| [`proton calendar settings links update`](../calendar/settings.md#links-update) | Rename a link |
| [`proton calendar settings list`](../calendar/settings.md#list) | List the calendar settings that can be changed |
| [`proton calendar settings set`](../calendar/settings.md#set) | Change one calendar setting |
| [`proton contacts create`](../contacts/contacts.md#create) | Create a contact |
| [`proton contacts delete`](../contacts/contacts.md#delete) | Delete contacts |
| [`proton contacts export`](../contacts/contacts.md#export) | Write contacts out as vCards |
| [`proton contacts get`](../contacts/contacts.md#get) | Show one contact in full |
| [`proton contacts import`](../contacts/contacts.md#import) | Read contacts in from a .vcf file |
| [`proton contacts list`](../contacts/contacts.md#list) | List contacts |
| [`proton contacts merge`](../contacts/contacts.md#merge) | Fold duplicate contacts into one |
| [`proton contacts update`](../contacts/contacts.md#update) | Change a contact's details |
| [`proton contacts emails list`](../contacts/emails.md#list) | List a contact's addresses and how mail to each is sent |
| [`proton contacts emails update`](../contacts/emails.md#update) | Change how mail to an address is sent |
| [`proton contacts groups add`](../contacts/groups.md#add) | Add contacts to a group |
| [`proton contacts groups create`](../contacts/groups.md#create) | Create a contact group |
| [`proton contacts groups delete`](../contacts/groups.md#delete) | Delete contact groups |
| [`proton contacts groups get`](../contacts/groups.md#get) | Show one group and the addresses in it |
| [`proton contacts groups list`](../contacts/groups.md#list) | List contact groups |
| [`proton contacts groups remove`](../contacts/groups.md#remove) | Remove contacts from a group |
| [`proton contacts groups update`](../contacts/groups.md#update) | Rename or recolor a contact group |
| [`proton contacts keys list`](../contacts/keys.md#list) | List the keys you trust for a contact |
| [`proton contacts keys trust`](../contacts/keys.md#trust) | Trust a public key so mail to a contact is encrypted to it |
| [`proton contacts keys untrust`](../contacts/keys.md#untrust) | Stop trusting a contact's keys |
| [`proton drive computers delete`](../drive/computers.md#delete) | Remove computers from Drive |
| [`proton drive computers list`](../drive/computers.md#list) | List the computers syncing to Drive |
| [`proton drive computers update`](../drive/computers.md#update) | Rename a computer |
| [`proton drive invitations abuse`](../drive/invitations.md#abuse) | Report what an invitation offers to Proton |
| [`proton drive invitations accept`](../drive/invitations.md#accept) | Accept invitations |
| [`proton drive invitations decline`](../drive/invitations.md#decline) | Decline invitations |
| [`proton drive invitations list`](../drive/invitations.md#list) | List invitations waiting for an answer |
| [`proton drive items abuse`](../drive/items.md#abuse) | Report something shared with you to Proton |
| [`proton drive items copy`](../drive/items.md#copy) | Copy files into another folder |
| [`proton drive items create`](../drive/items.md#create) | Create a folder, and any missing folder above it |
| [`proton drive items delete`](../drive/items.md#delete) | Delete files or folders permanently |
| [`proton drive items download`](../drive/items.md#download) | Download a file or folder |
| [`proton drive items get`](../drive/items.md#get) | Show a file or folder's details |
| [`proton drive items list`](../drive/items.md#list) | List what is in a folder |
| [`proton drive items move`](../drive/items.md#move) | Move files or folders into another folder |
| [`proton drive items revisions abuse`](../drive/items.md#revisions-abuse) | Report an earlier version of a shared file to Proton |
| [`proton drive items revisions delete`](../drive/items.md#revisions-delete) | Delete an earlier version permanently |
| [`proton drive items revisions download`](../drive/items.md#revisions-download) | Download an earlier version of a file |
| [`proton drive items revisions list`](../drive/items.md#revisions-list) | List a file's earlier versions |
| [`proton drive items revisions restore`](../drive/items.md#revisions-restore) | Restore a file to an earlier version |
| [`proton drive items share add`](../drive/items.md#share-add) | Invite someone to a file or folder |
| [`proton drive items share confirm`](../drive/items.md#share-confirm) | Let somebody in once they join Proton |
| [`proton drive items share get`](../drive/items.md#share-get) | Show how a file or folder is shared |
| [`proton drive items share remove`](../drive/items.md#share-remove) | Revoke someone's access, or cancel their invitation |
| [`proton drive items share resend`](../drive/items.md#share-resend) | Send an unanswered invitation again |
| [`proton drive items share update`](../drive/items.md#share-update) | Change what somebody may do with a file or folder |
| [`proton drive items trash`](../drive/items.md#trash) | Move files or folders to the trash |
| [`proton drive items update`](../drive/items.md#update) | Rename a file or folder |
| [`proton drive items upload`](../drive/items.md#upload) | Upload a file or directory |
| [`proton drive links create`](../drive/links.md#create) | Make a link that opens a file or folder for anyone |
| [`proton drive links get`](../drive/links.md#get) | Show the link on a file or folder, URL and all |
| [`proton drive links list`](../drive/links.md#list) | List the links you have made |
| [`proton drive links revoke`](../drive/links.md#revoke) | Stop the link on a file or folder working |
| [`proton drive photos albums add`](../drive/photos.md#albums-add) | Put photos into an album |
| [`proton drive photos albums create`](../drive/photos.md#albums-create) | Create an album |
| [`proton drive photos albums delete`](../drive/photos.md#albums-delete) | Delete albums |
| [`proton drive photos albums list`](../drive/photos.md#albums-list) | List albums |
| [`proton drive photos albums remove`](../drive/photos.md#albums-remove) | Take photos out of an album |
| [`proton drive photos albums share add`](../drive/photos.md#albums-share-add) | Invite someone to an album |
| [`proton drive photos albums share confirm`](../drive/photos.md#albums-share-confirm) | Let somebody in once they join Proton |
| [`proton drive photos albums share get`](../drive/photos.md#albums-share-get) | Show how an album is shared |
| [`proton drive photos albums share remove`](../drive/photos.md#albums-share-remove) | Revoke someone's access, or cancel their invitation |
| [`proton drive photos albums share resend`](../drive/photos.md#albums-share-resend) | Send an unanswered invitation again |
| [`proton drive photos albums share update`](../drive/photos.md#albums-share-update) | Change what somebody may do with an album |
| [`proton drive photos albums update`](../drive/photos.md#albums-update) | Rename an album, or change its cover |
| [`proton drive photos delete`](../drive/photos.md#delete) | Delete photos permanently |
| [`proton drive photos download`](../drive/photos.md#download) | Download photos |
| [`proton drive photos favorite`](../drive/photos.md#favorite) | Mark photos as favourites |
| [`proton drive photos links create`](../drive/photos.md#links-create) | Make a link that opens a photo for anyone |
| [`proton drive photos links get`](../drive/photos.md#links-get) | Show the link on a photo, URL and all |
| [`proton drive photos links revoke`](../drive/photos.md#links-revoke) | Stop the link on a photo working |
| [`proton drive photos list`](../drive/photos.md#list) | List photos |
| [`proton drive photos share add`](../drive/photos.md#share-add) | Invite someone to a photo |
| [`proton drive photos share confirm`](../drive/photos.md#share-confirm) | Let somebody in once they join Proton |
| [`proton drive photos share get`](../drive/photos.md#share-get) | Show how a photo is shared |
| [`proton drive photos share remove`](../drive/photos.md#share-remove) | Revoke someone's access, or cancel their invitation |
| [`proton drive photos share resend`](../drive/photos.md#share-resend) | Send an unanswered invitation again |
| [`proton drive photos share update`](../drive/photos.md#share-update) | Change what somebody may do with a photo |
| [`proton drive photos trash`](../drive/photos.md#trash) | Move photos to the trash |
| [`proton drive photos unfavorite`](../drive/photos.md#unfavorite) | Remove photos from favourites |
| [`proton drive photos upload`](../drive/photos.md#upload) | Upload a photo to the library |
| [`proton drive settings get`](../drive/settings.md#get) | Show the drive settings now in effect |
| [`proton drive settings list`](../drive/settings.md#list) | List the drive settings that can be changed |
| [`proton drive settings set`](../drive/settings.md#set) | Change one drive setting |
| [`proton drive shared add`](../drive/shared.md#add) | Add a public link to what is shared with you |
| [`proton drive shared leave`](../drive/shared.md#leave) | Give up an item somebody shared with you |
| [`proton drive shared list`](../drive/shared.md#list) | List what other people have shared with you |
| [`proton drive shared remove`](../drive/shared.md#remove) | Forget a public link you saved |
| [`proton drive sharing list`](../drive/sharing.md#list) | List what you have shared with other people |
| [`proton drive sync apply`](../drive/sync.md#apply) | Sync every folder once |
| [`proton drive sync create`](../drive/sync.md#create) | Sync a folder on this computer with a Drive folder |
| [`proton drive sync delete`](../drive/sync.md#delete) | Stop syncing folders |
| [`proton drive sync get`](../drive/sync.md#get) | Show a sync |
| [`proton drive sync list`](../drive/sync.md#list) | List the folders this computer syncs |
| [`proton drive sync update`](../drive/sync.md#update) | Change what a sync leaves out |
| [`proton drive sync watch`](../drive/sync.md#watch) | Keep every folder in sync until you stop it |
| [`proton drive trash empty`](../drive/trash.md#empty) | Delete everything in the trash, permanently |
| [`proton drive trash list`](../drive/trash.md#list) | List what is in the trash |
| [`proton drive trash restore`](../drive/trash.md#restore) | Put items back where they came from |
| [`proton drive volumes delete`](../drive/volumes.md#delete) | Delete a locked volume and everything on it |
| [`proton drive volumes list`](../drive/volumes.md#list) | List the volumes your files and photos are kept on |
| [`proton drive volumes restore`](../drive/volumes.md#restore) | Put the files of a locked volume back |
| [`proton index create`](../index/index.md#create) | Index an app so its contents can be searched |
| [`proton index delete`](../index/index.md#delete) | Remove an index from this machine |
| [`proton index list`](../index/index.md#list) | List what is indexed on this machine |
| [`proton index update`](../index/index.md#update) | Bring every index up to date |
| [`proton index watch`](../index/index.md#watch) | Keep every index current until you stop it |
| [`proton mail conversations attachments download`](../mail/conversations.md#attachments-download) | Download and decrypt attachments from a thread |
| [`proton mail conversations attachments list`](../mail/conversations.md#attachments-list) | List every attachment in a thread |
| [`proton mail conversations count`](../mail/conversations.md#count) | Count the threads in each folder and label |
| [`proton mail conversations delete`](../mail/conversations.md#delete) | Delete threads permanently |
| [`proton mail conversations export`](../mail/conversations.md#export) | Write a whole thread out as .eml files or one mbox |
| [`proton mail conversations forward`](../mail/conversations.md#forward) | Forward the newest message in a thread |
| [`proton mail conversations get`](../mail/conversations.md#get) | Show a whole thread, decrypted |
| [`proton mail conversations label`](../mail/conversations.md#label) | Attach a label to threads |
| [`proton mail conversations list`](../mail/conversations.md#list) | List threads in a folder |
| [`proton mail conversations mark read`](../mail/conversations.md#mark-read) | Mark threads as read |
| [`proton mail conversations mark unread`](../mail/conversations.md#mark-unread) | Mark threads as unread |
| [`proton mail conversations move`](../mail/conversations.md#move) | Move threads to a folder |
| [`proton mail conversations reply`](../mail/conversations.md#reply) | Reply to the newest message in a thread |
| [`proton mail conversations snooze`](../mail/conversations.md#snooze) | Take threads out of the inbox until later |
| [`proton mail conversations star`](../mail/conversations.md#star) | Star threads |
| [`proton mail conversations trash`](../mail/conversations.md#trash) | Move threads to the trash |
| [`proton mail conversations unlabel`](../mail/conversations.md#unlabel) | Detach a label from threads |
| [`proton mail conversations unsnooze`](../mail/conversations.md#unsnooze) | Bring snoozed threads back to the inbox now |
| [`proton mail conversations unstar`](../mail/conversations.md#unstar) | Remove the star from threads |
| [`proton mail conversations update`](../mail/conversations.md#update) | Change when threads delete themselves |
| [`proton mail drafts create`](../mail/drafts.md#create) | Save a draft without sending it |
| [`proton mail drafts delete`](../mail/drafts.md#delete) | Delete drafts |
| [`proton mail drafts list`](../mail/drafts.md#list) | List drafts |
| [`proton mail drafts send`](../mail/drafts.md#send) | Send a draft as it stands |
| [`proton mail drafts update`](../mail/drafts.md#update) | Change a draft's recipients, subject, body or attachments |
| [`proton mail mailing-lists get`](../mail/mailing-lists.md#get) | Show one mailing list in full |
| [`proton mail mailing-lists list`](../mail/mailing-lists.md#list) | List the senders that write to you as a list |
| [`proton mail mailing-lists remove`](../mail/mailing-lists.md#remove) | Drop a mailing list from the listing |
| [`proton mail mailing-lists unsubscribe`](../mail/mailing-lists.md#unsubscribe) | Ask a mailing list to stop writing to you |
| [`proton mail mailing-lists update`](../mail/mailing-lists.md#update) | Set what happens to a mailing list's mail |
| [`proton mail messages attachments download`](../mail/messages.md#attachments-download) | Download and decrypt attachments |
| [`proton mail messages attachments list`](../mail/messages.md#attachments-list) | List a message's attachments |
| [`proton mail messages count`](../mail/messages.md#count) | Count the messages in each folder and label |
| [`proton mail messages delete`](../mail/messages.md#delete) | Delete messages permanently |
| [`proton mail messages empty`](../mail/messages.md#empty) | Delete everything in a folder, permanently |
| [`proton mail messages export`](../mail/messages.md#export) | Write messages out as .eml or mbox files |
| [`proton mail messages forward`](../mail/messages.md#forward) | Forward a message |
| [`proton mail messages get`](../mail/messages.md#get) | Show one message, decrypted |
| [`proton mail messages label`](../mail/messages.md#label) | Attach a label to messages |
| [`proton mail messages list`](../mail/messages.md#list) | List messages in a folder |
| [`proton mail messages mark legitimate`](../mail/messages.md#mark-legitimate) | Mark a message Proton flagged as legitimate |
| [`proton mail messages mark phishing`](../mail/messages.md#mark-phishing) | Report a message to Proton as phishing |
| [`proton mail messages mark read`](../mail/messages.md#mark-read) | Mark messages as read |
| [`proton mail messages mark unread`](../mail/messages.md#mark-unread) | Mark messages as unread |
| [`proton mail messages move`](../mail/messages.md#move) | Move messages to a folder |
| [`proton mail messages receipt`](../mail/messages.md#receipt) | Tell the sender you read their message |
| [`proton mail messages reply`](../mail/messages.md#reply) | Reply to a message |
| [`proton mail messages send`](../mail/messages.md#send) | Compose and send a message |
| [`proton mail messages star`](../mail/messages.md#star) | Star messages |
| [`proton mail messages trackers list`](../mail/messages.md#trackers-list) | List the trackers blocked in a message |
| [`proton mail messages trash`](../mail/messages.md#trash) | Move messages to the trash |
| [`proton mail messages unlabel`](../mail/messages.md#unlabel) | Detach a label from messages |
| [`proton mail messages unschedule`](../mail/messages.md#unschedule) | Cancel a scheduled send, returning the message to drafts |
| [`proton mail messages unstar`](../mail/messages.md#unstar) | Remove the star from messages |
| [`proton mail messages unsubscribe`](../mail/messages.md#unsubscribe) | Ask the mailing list a message came from to stop |
| [`proton mail messages update`](../mail/messages.md#update) | Change when messages delete themselves |
| [`proton mail messages watch`](../mail/messages.md#watch) | Print each message as it arrives |
| [`proton mail protected attachments download`](../mail/protected.md#attachments-download) | Download and decrypt attachments |
| [`proton mail protected attachments list`](../mail/protected.md#attachments-list) | List a password-protected message's attachments |
| [`proton mail protected get`](../mail/protected.md#get) | Show a password-protected message, decrypted |
| [`proton mail protected reply`](../mail/protected.md#reply) | Reply to a password-protected message |
| [`proton mail settings addresses create`](../mail/settings.md#addresses-create) | Add an address to the account |
| [`proton mail settings addresses delete`](../mail/settings.md#addresses-delete) | Delete addresses |
| [`proton mail settings addresses disable`](../mail/settings.md#addresses-disable) | Stop an address sending and receiving |
| [`proton mail settings addresses enable`](../mail/settings.md#addresses-enable) | Let a disabled address send and receive again |
| [`proton mail settings addresses get`](../mail/settings.md#addresses-get) | Show one address, including its signature |
| [`proton mail settings addresses list`](../mail/settings.md#addresses-list) | List the addresses on the account |
| [`proton mail settings addresses reorder`](../mail/settings.md#addresses-reorder) | Make an address the default, or set their order |
| [`proton mail settings addresses update`](../mail/settings.md#addresses-update) | Set an address's display name or signature |
| [`proton mail settings autoreply disable`](../mail/settings.md#autoreply-disable) | Turn the auto-reply off, keeping its schedule |
| [`proton mail settings autoreply enable`](../mail/settings.md#autoreply-enable) | Turn the auto-reply on, keeping its schedule |
| [`proton mail settings autoreply get`](../mail/settings.md#autoreply-get) | Show the auto-reply and its schedule |
| [`proton mail settings autoreply set`](../mail/settings.md#autoreply-set) | Configure the auto-reply and turn it on |
| [`proton mail settings categories disable`](../mail/settings.md#categories-disable) | Hide categories from the inbox |
| [`proton mail settings categories enable`](../mail/settings.md#categories-enable) | Show categories as tabs in the inbox |
| [`proton mail settings categories list`](../mail/settings.md#categories-list) | List the categories, and which show and notify |
| [`proton mail settings categories update`](../mail/settings.md#categories-update) | Change whether a category notifies |
| [`proton mail settings domains create`](../mail/settings.md#domains-create) | Add a custom domain to the account |
| [`proton mail settings domains delete`](../mail/settings.md#domains-delete) | Remove a custom domain |
| [`proton mail settings domains get`](../mail/settings.md#domains-get) | Show a domain's DNS entries and their status |
| [`proton mail settings domains list`](../mail/settings.md#domains-list) | List the custom domains on the account |
| [`proton mail settings domains update`](../mail/settings.md#domains-update) | Set the address that catches stray mail |
| [`proton mail settings filters apply`](../mail/settings.md#filters-apply) | Run filters over mail that is already in the mailbox |
| [`proton mail settings filters create`](../mail/settings.md#filters-create) | Create a filter |
| [`proton mail settings filters delete`](../mail/settings.md#filters-delete) | Delete filters |
| [`proton mail settings filters disable`](../mail/settings.md#filters-disable) | Disable filters |
| [`proton mail settings filters enable`](../mail/settings.md#filters-enable) | Enable filters |
| [`proton mail settings filters get`](../mail/settings.md#filters-get) | Show what a filter matches and does |
| [`proton mail settings filters list`](../mail/settings.md#filters-list) | List your filters |
| [`proton mail settings filters reorder`](../mail/settings.md#filters-reorder) | Set the order filters run in |
| [`proton mail settings filters update`](../mail/settings.md#filters-update) | Change what a filter is called, matches, or does |
| [`proton mail settings folders create`](../mail/settings.md#folders-create) | Create a folder |
| [`proton mail settings folders delete`](../mail/settings.md#folders-delete) | Delete folders |
| [`proton mail settings folders list`](../mail/settings.md#folders-list) | List your folders |
| [`proton mail settings folders reorder`](../mail/settings.md#folders-reorder) | Set the order your folders are kept in |
| [`proton mail settings folders update`](../mail/settings.md#folders-update) | Rename a folder, recolor it, or move it |
| [`proton mail settings forwarding accept`](../mail/settings.md#forwarding-accept) | Accept forwardings sent to you |
| [`proton mail settings forwarding create`](../mail/settings.md#forwarding-create) | Forward one of your addresses to another address |
| [`proton mail settings forwarding decline`](../mail/settings.md#forwarding-decline) | Decline forwardings sent to you |
| [`proton mail settings forwarding delete`](../mail/settings.md#forwarding-delete) | Stop forwardings, in either direction |
| [`proton mail settings forwarding disable`](../mail/settings.md#forwarding-disable) | Pause forwardings without taking them down |
| [`proton mail settings forwarding enable`](../mail/settings.md#forwarding-enable) | Resume paused forwardings |
| [`proton mail settings forwarding get`](../mail/settings.md#forwarding-get) | Show one forwarding |
| [`proton mail settings forwarding list`](../mail/settings.md#forwarding-list) | List forwardings in both directions |
| [`proton mail settings forwarding resend`](../mail/settings.md#forwarding-resend) | Ask the forwardee again |
| [`proton mail settings get`](../mail/settings.md#get) | Show the mail settings now in effect |
| [`proton mail settings imports cancel`](../mail/settings.md#imports-cancel) | Stop an import that is running |
| [`proton mail settings imports create`](../mail/settings.md#imports-create) | Bring another mailbox in over IMAP |
| [`proton mail settings imports delete`](../mail/settings.md#imports-delete) | Forget the record of a finished import |
| [`proton mail settings imports get`](../mail/settings.md#imports-get) | Show one import, folder by folder |
| [`proton mail settings imports list`](../mail/settings.md#imports-list) | List the imports on the account |
| [`proton mail settings imports resume`](../mail/settings.md#imports-resume) | Set a stopped import going again |
| [`proton mail settings imports undo`](../mail/settings.md#imports-undo) | Take back everything an import brought in |
| [`proton mail settings labels create`](../mail/settings.md#labels-create) | Create a label |
| [`proton mail settings labels delete`](../mail/settings.md#labels-delete) | Delete labels |
| [`proton mail settings labels list`](../mail/settings.md#labels-list) | List your labels |
| [`proton mail settings labels reorder`](../mail/settings.md#labels-reorder) | Set the order your labels are kept in |
| [`proton mail settings labels update`](../mail/settings.md#labels-update) | Rename or recolor a label |
| [`proton mail settings list`](../mail/settings.md#list) | List the mail settings that can be changed |
| [`proton mail settings senders allow`](../mail/settings.md#senders-allow) | Always let someone reach the inbox |
| [`proton mail settings senders block`](../mail/settings.md#senders-block) | Send someone's mail straight to blocked |
| [`proton mail settings senders list`](../mail/settings.md#senders-list) | List every standing decision about a sender |
| [`proton mail settings senders remove`](../mail/settings.md#senders-remove) | Drop a standing decision, letting the spam filter decide again |
| [`proton mail settings senders spam`](../mail/settings.md#senders-spam) | Send someone's mail straight to spam |
| [`proton mail settings set`](../mail/settings.md#set) | Change one mail setting |
| [`proton mail settings smtp-tokens create`](../mail/settings.md#smtp-tokens-create) | Make a token for a device to send with |
| [`proton mail settings smtp-tokens delete`](../mail/settings.md#smtp-tokens-delete) | Stop a token working |
| [`proton mail settings smtp-tokens get`](../mail/settings.md#smtp-tokens-get) | Show a token and where the device it is for connects |
| [`proton mail settings smtp-tokens list`](../mail/settings.md#smtp-tokens-list) | List the tokens on the account |
| [`proton meet meetings create`](../meet/meetings.md#create) | Schedule a meeting and print its link |
| [`proton meet meetings delete`](../meet/meetings.md#delete) | Delete a meeting |
| [`proton meet meetings get`](../meet/meetings.md#get) | Show one meeting, link and all |
| [`proton meet meetings list`](../meet/meetings.md#list) | List your meetings |
| [`proton meet meetings update`](../meet/meetings.md#update) | Rename a meeting, or move it to another time |
| [`proton meet rooms create`](../meet/rooms.md#create) | Create a room and print its link |
| [`proton meet rooms delete`](../meet/rooms.md#delete) | Delete a room |
| [`proton meet rooms get`](../meet/rooms.md#get) | Show one room, link and all |
| [`proton meet rooms list`](../meet/rooms.md#list) | List your rooms |
| [`proton meet rooms rotate`](../meet/rooms.md#rotate) | Give your personal room a new link |
| [`proton meet rooms update`](../meet/rooms.md#update) | Rename a room |
| [`proton pass aliases contacts allow`](../pass/aliases.md#contacts-allow) | Let a contact's mail reach you again |
| [`proton pass aliases contacts block`](../pass/aliases.md#contacts-block) | Stop a contact's mail reaching you |
| [`proton pass aliases contacts create`](../pass/aliases.md#contacts-create) | Make an address that writes to somebody as the alias |
| [`proton pass aliases contacts delete`](../pass/aliases.md#contacts-delete) | Remove an address an alias can write to |
| [`proton pass aliases contacts list`](../pass/aliases.md#contacts-list) | List the addresses an alias can write to |
| [`proton pass aliases create`](../pass/aliases.md#create) | Create an alias |
| [`proton pass aliases disable`](../pass/aliases.md#disable) | Stop receiving mail sent to an alias |
| [`proton pass aliases enable`](../pass/aliases.md#enable) | Start receiving mail sent to an alias |
| [`proton pass aliases list`](../pass/aliases.md#list) | List your aliases |
| [`proton pass breaches create`](../pass/breaches.md#create) | Have Proton watch an address you own elsewhere |
| [`proton pass breaches delete`](../pass/breaches.md#delete) | Stop Proton watching an address you added |
| [`proton pass breaches disable`](../pass/breaches.md#disable) | Stop Proton watching an address |
| [`proton pass breaches enable`](../pass/breaches.md#enable) | Have Proton watch an address again |
| [`proton pass breaches get`](../pass/breaches.md#get) | Show the breaches one address has appeared in |
| [`proton pass breaches list`](../pass/breaches.md#list) | List the addresses Proton watches, and how many breaches each is in |
| [`proton pass breaches resend`](../pass/breaches.md#resend) | Send the confirmation code again |
| [`proton pass breaches resolve`](../pass/breaches.md#resolve) | Mark an address's current breaches as resolved |
| [`proton pass breaches verify`](../pass/breaches.md#verify) | Confirm an address with the code Proton emailed it |
| [`proton pass folders create`](../pass/folders.md#create) | Create a folder |
| [`proton pass folders delete`](../pass/folders.md#delete) | Delete folders, and everything inside them |
| [`proton pass folders list`](../pass/folders.md#list) | List the folders in your vaults |
| [`proton pass folders update`](../pass/folders.md#update) | Rename a folder |
| [`proton pass invitations accept`](../pass/invitations.md#accept) | Take what somebody offered you |
| [`proton pass invitations decline`](../pass/invitations.md#decline) | Turn down what somebody offered you |
| [`proton pass invitations list`](../pass/invitations.md#list) | List what other people have offered you |
| [`proton pass items attachments download`](../pass/items.md#attachments-download) | Download and decrypt attachments |
| [`proton pass items attachments list`](../pass/items.md#attachments-list) | List an item's attachments |
| [`proton pass items attachments restore`](../pass/items.md#attachments-restore) | Put a removed attachment back on an item |
| [`proton pass items attachments update`](../pass/items.md#attachments-update) | Rename an attachment |
| [`proton pass items create`](../pass/items.md#create) | Create an item |
| [`proton pass items delete`](../pass/items.md#delete) | Delete items permanently |
| [`proton pass items exclude`](../pass/items.md#exclude) | Leave logins out of Pass Monitor's checks |
| [`proton pass items get`](../pass/items.md#get) | Show one item, decrypted |
| [`proton pass items include`](../pass/items.md#include) | Bring logins back into Pass Monitor's checks |
| [`proton pass items list`](../pass/items.md#list) | List items across your vaults |
| [`proton pass items move`](../pass/items.md#move) | Put items in another vault or folder |
| [`proton pass items passkeys list`](../pass/items.md#passkeys-list) | List the passkeys stored against a login |
| [`proton pass items passkeys remove`](../pass/items.md#passkeys-remove) | Take a passkey off a login |
| [`proton pass items pin`](../pass/items.md#pin) | Keep items at the top of the list |
| [`proton pass items revisions get`](../pass/items.md#revisions-get) | Show one earlier version, decrypted |
| [`proton pass items revisions list`](../pass/items.md#revisions-list) | Show what an item used to be |
| [`proton pass items revisions restore`](../pass/items.md#revisions-restore) | Put an item back to an earlier version |
| [`proton pass items share add`](../pass/items.md#share-add) | Offer one item to somebody |
| [`proton pass items share confirm`](../pass/items.md#share-confirm) | Let somebody into an item once they join Proton |
| [`proton pass items share get`](../pass/items.md#share-get) | Show how an item is shared |
| [`proton pass items share remove`](../pass/items.md#share-remove) | Take somebody's access to an item away |
| [`proton pass items share update`](../pass/items.md#share-update) | Change what somebody may do with an item |
| [`proton pass items totp`](../pass/items.md#totp) | Print the current two-factor code for an item |
| [`proton pass items trash`](../pass/items.md#trash) | Move items to the trash |
| [`proton pass items unpin`](../pass/items.md#unpin) | Stop keeping items at the top |
| [`proton pass items update`](../pass/items.md#update) | Change an item's fields |
| [`proton pass links create`](../pass/links.md#create) | Make a link that shows one item |
| [`proton pass links get`](../pass/links.md#get) | Show one link, URL and all |
| [`proton pass links list`](../pass/links.md#list) | List the links you have made |
| [`proton pass links revoke`](../pass/links.md#revoke) | Stop a link working |
| [`proton pass export`](../pass/pass.md#export) | Write the vaults you own out to a file |
| [`proton pass generate`](../pass/pass.md#generate) | Make a password |
| [`proton pass import`](../pass/pass.md#import) | Read items in from a password manager's export |
| [`proton pass settings access-tokens activity list`](../pass/settings.md#access-tokens-activity-list) | List what a token has done |
| [`proton pass settings access-tokens create`](../pass/settings.md#access-tokens-create) | Make a token for a program to use |
| [`proton pass settings access-tokens delete`](../pass/settings.md#access-tokens-delete) | Stop a token working |
| [`proton pass settings access-tokens get`](../pass/settings.md#access-tokens-get) | Show a token and the vaults it reads |
| [`proton pass settings access-tokens list`](../pass/settings.md#access-tokens-list) | List the tokens, expired ones included |
| [`proton pass settings access-tokens update`](../pass/settings.md#access-tokens-update) | Change which vaults a token reads |
| [`proton pass settings domains create`](../pass/settings.md#domains-create) | Add a domain of your own for aliases |
| [`proton pass settings domains delete`](../pass/settings.md#domains-delete) | Remove a domain of your own |
| [`proton pass settings domains get`](../pass/settings.md#domains-get) | Show a domain, with the DNS entries a custom one needs |
| [`proton pass settings domains list`](../pass/settings.md#domains-list) | List the domains an alias can be made on |
| [`proton pass settings domains update`](../pass/settings.md#domains-update) | Change a domain: the default, catch-all or names |
| [`proton pass settings extra-password disable`](../pass/settings.md#extra-password-disable) | Remove the extra password from Pass |
| [`proton pass settings extra-password enable`](../pass/settings.md#extra-password-enable) | Protect Pass with an extra password |
| [`proton pass settings extra-password get`](../pass/settings.md#extra-password-get) | Show whether Pass has an extra password |
| [`proton pass settings mailboxes create`](../pass/settings.md#mailboxes-create) | Add an address for aliases to forward to |
| [`proton pass settings mailboxes delete`](../pass/settings.md#mailboxes-delete) | Remove an address aliases forward to |
| [`proton pass settings mailboxes list`](../pass/settings.md#mailboxes-list) | List the addresses your aliases forward to |
| [`proton pass settings mailboxes resend`](../pass/settings.md#mailboxes-resend) | Send the confirmation code again |
| [`proton pass settings mailboxes update`](../pass/settings.md#mailboxes-update) | Change a mailbox |
| [`proton pass settings mailboxes verify`](../pass/settings.md#mailboxes-verify) | Confirm an address with the code Proton emailed it |
| [`proton pass shared list`](../pass/shared.md#list) | List the items other people have shared with you |
| [`proton pass sharing list`](../pass/sharing.md#list) | List the items you have shared |
| [`proton pass trash empty`](../pass/trash.md#empty) | Delete everything in the trash, permanently |
| [`proton pass trash list`](../pass/trash.md#list) | List what is in the trash |
| [`proton pass trash restore`](../pass/trash.md#restore) | Put items back where they came from |
| [`proton pass vaults create`](../pass/vaults.md#create) | Create a vault |
| [`proton pass vaults delete`](../pass/vaults.md#delete) | Delete vaults, and everything in them |
| [`proton pass vaults get`](../pass/vaults.md#get) | Show one vault in full |
| [`proton pass vaults hide`](../pass/vaults.md#hide) | Keep vaults out of your listings |
| [`proton pass vaults list`](../pass/vaults.md#list) | List your vaults |
| [`proton pass vaults share add`](../pass/vaults.md#share-add) | Offer a vault to somebody |
| [`proton pass vaults share confirm`](../pass/vaults.md#share-confirm) | Let somebody into a vault once they join Proton |
| [`proton pass vaults share get`](../pass/vaults.md#share-get) | Show who can open a vault |
| [`proton pass vaults share remove`](../pass/vaults.md#share-remove) | Take somebody's access to a vault away |
| [`proton pass vaults share update`](../pass/vaults.md#share-update) | Change what somebody may do with a vault |
| [`proton pass vaults transfer`](../pass/vaults.md#transfer) | Make somebody else the owner of a vault |
| [`proton pass vaults unhide`](../pass/vaults.md#unhide) | Bring hidden vaults back into your listings |
| [`proton pass vaults update`](../pass/vaults.md#update) | Rename a vault, or change how it looks |
| [`proton changelog`](../proton.md#changelog) | Print what each release changed |
| [`proton completion`](../proton.md#completion) | Generate a shell completion script |
| [`proton report`](../proton.md#report) | Collect what a bug report needs |
| [`proton skill`](../proton.md#skill) | Print the skill that teaches an AI agent to use proton |
| [`proton uninstall`](../proton.md#uninstall) | Remove a curl/PowerShell-installed proton |
| [`proton update`](../proton.md#update) | Update proton to the latest release |
| [`proton version`](../proton.md#version) | Print the version and build information |

## Flags that work on every command

These are declared on the root, so any command takes them and they mean the same thing everywhere.

| Flag | Description |
| --- | --- |
| `--config string` | Settings file to read (env: PROTON_CONFIG; default: config.yaml in the config directory) |
| `--confirm string` | Which commands stop for a yes: default, deletions, mutations, reads, all (env: PROTON_CONFIRM) |
| `--download-limit string` | Download at most this fast, as 20MB/s, or none (default none) |
| `-n, --dry-run` | Preview mutations without applying them |
| `--force-color` | Force colored output, even when piped (env: FORCE_COLOR) |
| `--full-ids` | Show full IDs in interactive output (default: shortened to 8 chars on TTY) |
| `--log-level string` | Logging verbosity: debug, info, warn, error (env: PROTON_LOG_LEVEL) |
| `--no-color` | Disable colored output (env: NO_COLOR) |
| `--no-id-cache` | Keep no record of the IDs and names shown, and print IDs in full (env: PROTON_NO_ID_CACHE) |
| `--no-input` | Never prompt; a missing credential becomes an error (env: PROTON_NO_INPUT) |
| `--no-log` | Write no diagnostic log for this run (env: PROTON_NO_LOG) |
| `-o, --output string` | Output format: text, json, yaml (default "text") |
| `-p, --profile string` | Profile to act as (env: PROTON_PROFILE; default: default) |
| `-q, --quiet` | Suppress non-essential stderr output |
| `--upload-limit string` | Upload at most this fast, as 5MB/s, or none (default none) |
| `--verified string` | A human verification already solved, as the refusal printed it (env: PROTON_VERIFIED) |
| `-y, --yes` | Answer confirmation prompts with yes |
| `--zone string` | IANA time zone to work in (env: TZ; default: your system zone) |

See [Settings, files and environment](../using/settings.md) for what each one changes, and [Output and exit codes](../using/output.md) for what a command answers with.
