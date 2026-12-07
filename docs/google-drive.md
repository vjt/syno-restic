# Google Drive as a destination

syno-restic reaches Google Drive through rclone, with an OAuth client of your own: Google ties every client to the
Google Cloud project that made it, so yours, and its quota, are yours alone. Setting it up takes a Google account
and, once, a computer with a web browser and [rclone](https://rclone.org/downloads/) (1.76 or later, the version the
package carries).

Google's console moves things around from time to time: the names below are the ones it uses at the time of
writing. Where an older name is still common, it is given in brackets.

## 1. Create a Google Cloud project

Open the [Google Cloud console](https://console.cloud.google.com/), signed in to the Google account whose Drive will
keep the backups, and create a project (the project picker at the top, then «New project»). Any name will do, for
instance `syno-restic`. Make sure the new project is the selected one for the next steps.

## 2. Enable the Google Drive API

«APIs & Services» → «Library», search for «Google Drive API», open it and press «Enable».

## 3. Consent screen: External, and in production

Open «Google Auth Platform» («OAuth consent screen»). Google asks for an app name, a support email and a contact
email: anything of yours. As the audience («User type») choose **External**.

Then, under «Audience», press **«Publish app»**, so that the publishing status reads **«In production»**. This step
matters: while the status is «Testing», Google lets the refresh token expire after seven days, and on the eighth
day every backup to this destination stops. Google does not need to verify the app for your own use: it only shows
a warning when you authorize it (step 6).

## 4. Create an OAuth client ID of type «Desktop app»

«Clients» («Credentials» → «Create credentials» → «OAuth client ID»), application type **Desktop app**, any name.
Google shows the client ID and the client secret: copy both into syno-restic's «Add Google Drive» form (Destinations).

## 5. The access: `drive.file` or `drive`

The form offers two scopes:

- **`drive.file`, «only what this client created»**: rclone sees only the files and folders this OAuth client made.
  The rest of your Drive stays out of its reach. Choose it for a new repository.
- **`drive`, «everything»**: the whole Drive. It is needed only to open a repository that another client created:
  one made by rclone with another client ID, or uploaded by hand. With `drive.file` such a repository is invisible:
  the plan's repository check finds nothing there.

For a shared drive, fill in its ID too: open the shared drive in a browser, the ID is what follows `/folders/` in the
address.

## 6. Authorize: run the command, paste back what it prints

In the form, press «Show the authorization command». It shows a line like:

```
rclone authorize "drive" "eyJjbGllbnRfaWQiOi…"
```

The quoted block carries the client ID, the secret and the scope you chose. Run that line on any computer with a web
browser and rclone (it need not be the NAS, nor on the same network). A browser opens on Google's sign-in: sign in
with the account whose Drive will keep the backups. Google may warn that it has not verified the app: it is your
own, so choose «Advanced», then «Go to `<your app name>` (unsafe)». Allow the access it asks for.

rclone then prints:

```
Paste the following into your remote machine --->
eyJ0b2tlbiI6Ins…
<---End paste
```

Copy the lines between `Paste the following…` and `<---End paste`, with or without those two lines but nothing else,
paste them into the form's «What rclone printed» field and press Save. syno-restic saves the destination and tests
it.

If the form answers «Google gave no refresh token», run the command again and grant every access Google asks for.
If it keeps answering so, remove the app's access from your Google account
([Third-party apps & services](https://myaccount.google.com/connections)) and authorize once more: Google sends a
refresh token on a first grant.

To authorize an existing destination again (its token was revoked, or you changed the client), use its «Edit»: type
the client secret again, show the command, run it, paste. A destination saved again makes the plans that use it wait
for approval.

## 7. Drive's daily upload limit

Google Drive accepts at most **750 GB of uploads a day** for each user, all apps together. Past it, every upload
fails until the next day, and so does a backup that reaches it. A first backup larger than that is common: set the
plan's upload limit (in KiB/s) so that a day's run stays under it. At 8000 KiB/s a run uploads at most
about 708 GB in 24 hours. Once the first backup is complete, the daily changes are usually far smaller, and the limit
can go back to 0 (none).
