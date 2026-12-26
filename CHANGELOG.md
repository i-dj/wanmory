# Changelog

Each version's section becomes the notes of its GitHub Release, which Settings → System update shows.
Newest first; headings look like `## v0.5.1 — 2026-11-17`. Fixes start with `Fix: `.
Translations live in `website/src/i18n/locales/<lang>/changelog.ts`, one string per bullet in the same order.

## v0.7.4 — 2026-12-26

- Fix: Files that were deleted and later put back under the same name (a phone backing up again, for example) weren't added when their photos had been deleted permanently in Wanmory

## v0.7.3 — 2026-12-26

- Photos whose files were deleted outside Wanmory (in YesNAS's Files, over SMB…) now leave the library too, together with their thumbnails. Files that were moved keep their favorites and albums, files that are put back are added again, and photos on a drive that isn't connected are kept
- Fix: Downloading a photo whose file is gone saved an error message under the photo's name; it now says the original can't be found

## v0.7.2 — 2026-12-20

- Wanmory installed during YesNAS setup signs in with YesNAS by itself: it opens already signed in as whoever is signed in to YesNAS, with no admin to create first (YesNAS admins are Wanmory admins too)

## v0.7.1 — 2026-12-19

- Inside YesNAS, the photos you upload are saved in your own Photos folder on the NAS (phone backups in a folder of their own, and in an album of the same name), and uploads show in YesNAS's background tasks
- Photo sources can be moved to another folder: the files are moved in the background one at a time, and every photo stays viewable while they move
- Inside YesNAS the pages have a new look: new headers for the library, albums and people, AI picks and On this day side by side, a sharp vector map in Footprints, and a blurred preview of each photo while it loads
- The Ratings page can filter by 1 to 5 stars, several at once
- Update checks ask the release center first, so a bad release can be withdrawn and a serious fix can be required; images are also on Docker Hub (docker.io/yuzbit), now the default. Settings has a Report a problem card, and errors are reported with file paths and passwords removed
- Fix: Places in China often showed a district or town instead of the city; they are looked up again and show the city
- Fix: Inside YesNAS, after someone else signed in to YesNAS, Wanmory could keep showing the previous person's photos; it now signs in again as whoever is signed in to YesNAS

## v0.7.0 — 2026-12-15

- Photo sources: when Wanmory runs inside YesNAS, each member can add folders on the NAS in Settings → Photo sources. Folders are scanned where they are every 15 minutes and the files are never moved; you can only add folders you have permission to read in YesNAS, and a folder that goes offline keeps its photos until it is back
- Admins now see only their own photos and the ones shared with them, like every other member; photos from someone else's source folder are never visible to anyone else
- Deleting photos permanently now asks whether to delete the original files too, for photos from a source folder you can write to; otherwise only the library entry is removed and the files stay where they are
- Fix: The buttons at the top of the photo viewer were hard to see over bright photos; the top shade is darker and the icons have a shadow
- Fix: The home page jumped down when On this day finished loading; it now keeps its place. Pages with no photos show the same short message everywhere

## v0.6.2 — 2026-11-24

- Fix: The slideshow could freeze on its first picture while the slide counter kept going, when it started on two portrait photos shown side by side in a wide window; a video slide that never starts playing is now skipped after 8 seconds
- AI picks leave out low-quality photos: PNGs (screenshots and saved images), photos under 3 megapixels, files under 500 KB or heavily compressed for their size, and photos whose faces are all blurry. On this day covers and album banners put such photos last
- Photos in the photo folder that have no date or location of their own get them from the folder names, such as “2023”, “2019/07/Dali” or “Qingdao trip”, using a built-in offline list of about 400 places; the photo files are not changed, and photos imported earlier are filled in at the next start
- The sidebar collapses to icons on its own in windows narrower than 1200 px
- “Apply all suggestions” in Burst cleanup now sends large libraries in batches, so it works however many groups there are

## v0.6.1 — 2026-11-24

- Fix: Burst cleanup froze in large libraries with thousands of groups; it now shows the groups a batch at a time as you scroll, and picking a photo no longer redraws the whole page
- Fix: The slideshow could stall on a photo: when the large image takes more than a few seconds it shows the preview instead, it loads the next few photos ahead, and it keeps going past photos that are still being processed and past the end of what has loaded
- Faster for members who aren't admins: the server now turns off PostgreSQL's JIT compilation, which added about a third of a second to every query once photos became private (the library stats went from about 1 s to 40 ms)
- In the sidebar, Scenery, Food, Animals and Plants moved under More in Categories, next to Screenshots, Documents and IDs
- The mobile app in development has the native iOS tab bar, a redesigned sync page with pause and resume, and album sync that keeps going in the background and picks up again on its own

## v0.6.0 — 2026-11-19

- Photos are now private by default: each member sees only the photos they uploaded and the ones shared with them, in the library, People, Footprints, categories, search and albums. Existing photos become private to whoever uploaded them; photos without an uploader (imported from the photo folder, or uploaded before accounts existed) stay visible to everyone, and admins can see and manage everyone's photos
- Share with family members: select photos and click “Share with members”, or turn on “Share my library” in My account to share everything you upload, including future uploads; putting your own photos in a shared album also shares them with the people who can see it. Photos shared with you show the sharer's avatar before the title, and the filter menu lists you and the people who shared with you
- Deleting, restoring, hiding, adding to an album and sharing now confirm with a short notice at the bottom left; “Share…” in the More menu is now “Share externally…”
- Fix: Sorting by date added hid the timeline on the right when all photos were added in the same month; it now shows days
- The mobile app in development syncs large videos in resumable pieces and keeps its upload queue when restarted, and signing in once is enough (no Face ID lock)

## v0.5.2 — 2026-11-18

- The server can now sign in apps: with `"bearer": true` in the sign-in request it also returns the session token, which apps then send as `Authorization: Bearer <token>` instead of the browser cookie. This is groundwork for the Wanmory mobile app for iOS and Android, now in development in the `mobile/` folder of the repository
- Release notes on GitHub Releases are now written in English, with the translations on the website, and the notes of earlier releases were updated to match

## v0.5.1 — 2026-11-17

- System settings has a new “Minimum photos per person”: how many photos someone must appear in before they are listed in People — 2, 3, 5 or 10, default 3. Raising it takes apart unnamed people with too few photos; lowering it regroups unassigned faces. The first start after upgrading applies the default of 3 once
- Fix: Two faces in the same photo, and photos in Recently deleted, counted toward the photos needed for a new person, so people with only 2 photos were still listed
- Fix: With the AI tier on Automatic, every restart switched back to the default models and then back again, logging “reprocessing all photos” and requeuing AI jobs; the last automatic choice is now remembered
- Server and AI service logs and the output of the reset-password and purge commands are now in English; requests cut off when a browser closes a page are no longer logged as internal errors

## v0.5.0 — 2026-11-16

- Release notes in Settings → System update now appear in your interface language (using the 11 translations on the website), falling back to the Chinese original when they can't be fetched; the latest version's date no longer runs into “Released”
- Fix: The “Update available” badge next to the version in the sidebar wrapped onto two lines in English and other languages; it is now a shorter “Update” that fits on one line
- Fix: The “Upload media” button wrapped onto two lines in Japanese, French, Spanish and other languages; it now fits on one line in every language
- The README on GitHub is now in English by default with a Simplified Chinese version, adds quick deployment steps and uses product screenshots; the website home page title and description were rewritten around common searches like “AI photo album”, “Docker photo album” and “Google Photos alternative”, and the FAQ adds comparisons with Google Photos, iCloud, Immich, PhotoPrism and Synology Photos

## v0.4.9 — 2026-11-15

- The banner at the top of an album now picks a landscape photo with clear faces that fit, and crops around the faces instead of showing only a chin; it is picked again when photos are added or removed, or when you reopen the album
- Download a whole album: “Download album” in the album’s … menu and right-click menu packs it into a zip named after the album
- Fix: When adding photos to an album, photos already in it were still listed; they are now hidden, and the hint is shorter
- Growth on a person’s page shows the number of items under each age; Footprints puts the date range and the days/items count on separate lines so nothing is cut off; Together shows just the item count
- Fix: Hovering the “Upload media” button on the left left an uncolored strip in the middle
- The website home page has four new illustrated feature cards — drag-and-drop upload, resumable uploads, in-place import and batch download — and the hero badges are gone

## v0.4.8 — 2026-11-15

- Drop photos into a category such as Scenery or Food and they land in that category right after uploading, without waiting for AI to recognize them; drop onto an album cover in the album list to upload into that album; drop on People, Footprints and other pages to upload to the library
- The upload button on the left is now “Upload media”, with a button next to it for uploading a whole folder; dropping a folder works too, picking out the photos and videos inside
- People in photo info list only recognized people, no longer unknown faces; with a birthday it shows their age when the photo was taken, otherwise “N years ago”; the info panel no longer flickers when switching photos
- People: two photos of the same person are now enough for their own group (it used to take three); existing photos are regrouped once after upgrading
- Fix: Deleted photos were still queued for AI analysis, throwing off the task count and making new uploads wait behind them; deleted photos are now neither counted nor analyzed
- More compact task panel at the top right; admins can pause and resume AI analysis right from the panel
- When the AI service is unavailable, search still shows photos found by text and place; without models it tells you to download them
- Storage moved to System settings; “On this day” fits in one row without scrolling sideways; removed redundant notices such as “Generating thumbnails”; docker-compose.yml comments are now in English; the website’s live demo first explains the demo account and its limits

## v0.4.7 — 2026-11-13

- Fix: Uploading videos and other large files in Safari stalled for tens of seconds on every chunk, managing only a fraction of a MB per second on a local network; Safari is now as fast as Chrome (30 videos, 1.9 GB, in 25 seconds in testing)
- Settings → Background processing has a new “Wait after uploads”: AI waits 30 seconds to 4 hours after photos finish uploading, so it doesn't compete for resources between batches; combine it with the Night window to wait until night
- Simpler task panel at the top right: each task has one short line — what it's doing or why it's waiting on the left, time left on the right; without models it simply says “Download the models in Settings first”
- While uploading or paused, the × at the top right of the upload section cancels everything at once, keeping photos that already finished; time left no longer says “About”, and the wider panel keeps it from being cut off
- The sign-in line fits on exactly two lines in every language; menus and dialogs are less transparent, so they stay readable in browsers that skip the background blur
- Rewritten website docs: every install script option and prompt, what each uninstall option deletes, how to update, when AI runs, and running the AI service separately with uv on macOS / Windows / Linux

## v0.4.6 — 2026-11-12

- “Saving” after large uploads is much faster: the checksum is computed while the file is received, so the whole file is no longer read from disk again (a video of a few hundred MB used to take tens of seconds on a Raspberry Pi); for files over 20 MB the log records receive speed and save time, so a slow upload shows whether the network or the disk is the limit
- Smaller images: the server now uses a single-file ffmpeg instead of pulling in over 300 MB of unused libraries, cutting the download by about a third; the AI service image no longer ships its packaging tool
- “Importing photos” in the task panel counts up over the whole batch, instead of jumping between 2 and 10 while uploading
- New line on the sign-in page — “Gather the scattered fragments of time, and weave them into a poem of the years.” — written for each language; several texts that were never translated are now (night hours, content search, changing the port, forgotten password)

## v0.4.5 — 2026-11-12

- Fix: With large videos in a batch, AI analysis started once the photos were done while the videos were still uploading, competing with the upload; AI now waits as long as any file is still unfinished (a cancelled upload stops the wait at once, and one with no activity for 10 minutes no longer holds it up)
- Task panel at the top right: what each task does and its progress (time left, what it is waiting for) are on separate lines and wrap when needed, instead of being cut down to a few characters; the panel no longer scrolls sideways

## v0.4.4 — 2026-11-12

- Fix: Since v0.4.2, Wanmory gave the files in the data folder to the container's own user, so the host user (for example a Raspberry Pi user whose ID isn't 1000) couldn't delete uploaded photos and thumbnails; Wanmory now runs as the owner of the data folder, so everything it writes belongs to that user, and files left by earlier versions are given back
- Fix: Model files downloaded by the AI service belonged to root and couldn't be deleted on the host; they now go to the owner of the model folder
- Uninstall script: when a normal delete is refused, it deletes through a temporary container; only if that fails too does it say so, with the sudo command to run, instead of reporting both failure and success

## v0.4.3 — 2026-11-12

- New status capsule at the top right: while photos upload, import or go through AI analysis it appears left of the toolbar and says in a few words what is happening (Uploading 11%, Upload complete, Waiting for AI analysis, AI analysis 3 / 674); click it for upload progress, each file and background tasks. It replaces the upload window at the bottom left and the task icon at the top of the menu
- Uploads keep going when you switch to another page, and progress is visible on every page; closing or reloading the page while photos are still uploading asks first
- A stalled upload (the network dropped for a moment, no progress for 45 seconds) reconnects automatically and continues from where it stopped
- Fix: Without the AI models downloaded, the built-in text recognition still ran, so task progress looked like analysis was happening; now all AI analysis pauses until the models are downloaded, with a hint to download them in Settings → AI, and starts automatically afterwards

## v0.4.2 — 2026-11-12

- Fix: Wanmory could not start and kept restarting when the data folder wasn’t owned by the container’s user (for example after installing with sudo, or on a Raspberry Pi); it now fixes the folder’s owner on startup, and also works on USB drives and network shares where the owner can’t be changed
- Install script: waits up to 5 minutes before deciding whether Wanmory started; if it keeps restarting, the last log lines are shown, and “Installation complete” is no longer printed when it didn’t start; the closing hint no longer contains Chinese; it now opens with a welcome banner and the version being installed

## v0.4.1 — 2026-11-12

- Two-step verification: authenticator apps now show the entry as “Wanmory:username”, without the Chinese prefix; if you already turned it on, turn it off and scan again to get the new name

## v0.4.0 — 2026-11-12

- The interface now comes in 12 languages: 简体中文, 繁體中文, English, 日本語, 한국어, Deutsch, Français, Español, Português, Русский, Italiano, Tiếng Việt. Set it in My account; by default it follows your browser language, and it stays the same when you sign in on another device. Dates, numbers and place names follow the language too
- Two-step verification: turn it on in My account by scanning a QR code with an authenticator app (Google Authenticator, Microsoft Authenticator, 2FAS and others); signing in then asks for a 6-digit code after your password. You get 10 recovery codes for when your phone isn’t at hand
- Redesigned avatar picker: a crop preview on top that you can drag and zoom, and below it a choice of uploading an image, a photo from your library, the default avatar or a cartoon
- All dialogs now share one look: a centered icon, title and description, with two equal-width buttons below; deleting a member, album or model uses the same delete confirmation
- With photos selected, More now offers Share…: use the system share sheet to email them (the photos go straight into the attachments), AirDrop them or send them to other apps; the library must be opened over https or localhost
- When sorting by date added, the timeline on the right and the date groups above the photos use the date added too
- Security: repeated wrong passwords now lock sign-in for a while; the site can’t be embedded by other websites, and uploaded files are never run as web pages; the local network domain can be changed right in System settings
- The upload-complete notice now disappears after 10 seconds
- Fix: The background stuttered when a confirmation dialog opened

## v0.3.1 — 2026-11-11

- The Places map can now be zoomed and dragged: zoom with the mouse wheel or trackpad, double-click to zoom in, drag to pan, pinch with two fingers on phones, and use the buttons at the bottom right to zoom in, zoom out or show the whole world; at around country level it switches to a street map (online maps must be on) with cities, roads and place names, and the photo pins keep splitting as you zoom, down to individual spots; coming back from the photos returns you to where you were
- Website: the calendar on the releases page is now a month calendar with each day’s version numbers, and clicking a version jumps to its notes; fixed pages occasionally loading with no styling on slow networks or right after a site update

## v0.3.0 — 2026-11-11

- A new website: home, architecture, setup & docs, FAQ, releases and feedback, in 12 languages; it follows your browser language by default, and you can switch at the bottom of the page
- One-command install and uninstall scripts (install.sh, uninstall.sh): set the port, domain, database password and location, time zone, data directory and photo directory during install; you can choose where the database, data and models live (WANMORY_DB_DIR, WANMORY_DATA_DIR, WANMORY_MODELS_DIR), and WANMORY_DOMAIN sets the domain used on your local network
- Places is now a flat world map: countries you have visited are shown in a warm color, each city has a photo pin labeled with the city and country, and clicking one opens the photos taken there; the top right now offers just Map / Grid, and the street map and satellite globe are gone
- The Albums page now uses large cards: square covers with the name and item count below, a lock on private albums, and the creator’s name on albums made by someone else; deleting an album uses the standard confirmation dialog, and Add photos inside an album is now a prominent primary button
- The People page now shows large 3:4 portraits with the name and count below; click a name to rename. The person header is simpler: avatar, name and age, with the years and photo and video counts on the line below, and Photos, Growth, Places and Together tabs on the right; cards in Growth, Together and Places are the same size as on the People and Albums pages
- Every page title is now a single line: the large title followed by a gray description
- On phones and other narrow screens, a logo bar sits at the top, and the menu slides in from the right
- Demo account: the account named demo (change it with WANMORY_DEMO_USER) cannot change its password, sign out other devices or delete anything, but it can upload, and it can delete photos it uploaded and albums it created within the last 30 minutes
- Improvements to featured memories, sign-in history, avatars, aesthetic scoring, IP location and more

## v0.2.9 — 2026-11-09

- New logo: a single-stroke “M” inside a thin circle with a red dot; browser tabs now show an icon too
- The left menu can collapse into a narrow icon-only bar (click the logo to expand); it is now split into three groups, Main, Categories and Organize. Categories include Favorites, Rating, Videos, Scenery, Food, Animals and Plants, with Screenshots, Documents and IDs under More
- New Plants category, and Pets is now Animals (birds and zoo animals count too); searching a category name (Food, Scenery…) shows that category’s photos directly
- New My account page: click the avatar at the bottom left of the menu to change your avatar, name and password, see the devices you are signed in on (browser, IP, last used) and sign out other devices; the theme setting lives here too
- System settings are now a set of cards: Members, AI run mode (with a connection test and a warning if it cannot connect), Compute device, Model tier (downloaded models can be deleted), Background processing, Upload directory, Guest browsing, Online maps and System update; models now download automatically from whichever is faster, Hugging Face or a mirror in China
- All pop-up windows now share a translucent frosted look, with primary and secondary buttons; errors when adding a member or changing a password are shown right in the window
- An album’s Sharing settings are renamed Permissions: Everyone, Specific members, Only me
- Darker background in dark mode; all buttons and segmented controls across the app now share one style
- Fix: The background task icon kept spinning and showing 0 after all tasks had finished

## v0.2.8 — 2026-11-09

- The content area now has a white background (for more accurate photo colors) and the left menu is beige; storage usage at the bottom of the menu is now a small white card
- The play button is now just an orange circular icon, showing “Slideshow” on hover
- Cleaner person page header: no gradient, a thin border, avatar, name, age and birthday on top and four stats below; the birthday can be set or changed right under the name, and the header is identical across the Photos, Growth, Places and Together tabs

## v0.2.7 — 2026-11-09

- A brand-new warm look: off-white background, brick-orange accent, and a serif font for page titles, names, memories and dates; a new orange logo
- Every page now has a search box at the top (searching the whole library); the calendar, sort, filter and display size on the right are combined into one button group, and play is now an orange Slideshow button everywhere
- Photos in the library, favorites, albums and people are grouped by month, each group headed like “November 2026”
- On This Day is now a large single-photo card
- New person page header: large avatar, age and birthday, stats for photos, videos, years spanned and places visited, and the people they often appear with
- The left menu always stays visible (it no longer collapses when opening a person or album) and shows storage usage at the bottom; “Upload files” is renamed “Upload photos / videos”
- A single click on a photo opens it full size (⌘ / Ctrl or ⇧ click to multi-select); photos fade in when switching pages
- Fix: The top-right buttons and the timeline on the right jumped when switching pages, the screen flashed when opening a person, and the menu animation stuttered on iPad
- Dialogs and menus now have an opaque white background; the selection action bar, background tasks and upload window now use a light frosted style
- Forgot your password (even as the only admin, or if you have forgotten the name too)? On the machine running the app, run `docker compose exec server wanmory reset-password`; see “Forgot password” in the README

## v0.2.6 — 2026-11-08

- The title bar at the top of every page now has the same height and position, so titles and buttons no longer jump when switching pages
- Switching pages no longer briefly shows the previous page’s photos
- In light mode, the content area and the left menu share the same background
- Added Sign out at the bottom of the menu; the system settings gear is hidden for non-admins (click your avatar and name for your own settings)
- Everything clickable now shows a pointer cursor on hover

## v0.2.5 — 2026-11-08

- Simplified background task panel: faces, content and text are merged into one “AI recognition” row, and metadata and thumbnails into “Importing photos”; both show progress by photo count with an estimated time remaining
- With the Auto tier, a tier is settled sooner and processing starts faster even when the AI service is busy right after starting

## v0.2.4 — 2026-11-08

- The AI service uses less memory: idle models are unloaded automatically (after 5 minutes on machines with less than 8 GB of memory, 30 minutes on larger ones), the previous tier’s models are released after switching tiers, and no memory pool is reserved on low-memory machines. On a Raspberry Pi, the AI service uses very little memory when not processing photos
- New Auto tier (the default if no tier has been chosen): picked from the AI server’s hardware, Quality with a GPU, and on CPU only, Lite below 6 GB of memory and Balanced above; it follows along if you change AI servers. AI processing does not start until a tier is settled

## v0.2.3 — 2026-11-08

- Fix: Background tasks kept showing “AI paused: photos are uploading” long after the uploads had finished. Now only uploads actively transferring data count, and AI resumes 30 seconds after they finish
- The library header no longer shows “Processing / Done”; processing progress is now shown only by the task icon at the top of the menu

## v0.2.2 — 2026-11-08

- The version number is shown at the top of the menu; new System update in Settings shows the versions of the app and the AI service, tells you when a new version is available, and lists what is new in it
- Release notes are generated automatically when a new version is published

## v0.2.1 — 2026-11-08

- Background processing adapts to the machine: how many photos the AI handles at once and how many threads each model uses are set from whether there is a GPU, the core count and memory, so a Raspberry Pi no longer stalls
- AI processing schedule: When idle (the default; pauses while someone is uploading or thumbnails are being generated), Anytime, or At night only
- New Performance section in Settings where all of the above can be changed by hand; the AI tier is recommended from the server’s hardware
- Background task icon at the top of the menu: appears while tasks are running, and opens to show each task type’s progress and whether AI is paused
- The deployment docker-compose.yml now includes the database, so a single file is enough to install

## v0.2.0 — 2026-11-03

- Guest browsing: view shared photos and albums read-only without signing in (can be turned off in Settings)
- New sign-in window
- Albums can be made private or shared only with specific members; a private album can also hide the photos you uploaded to it

## v0.1.0 — 2026-11-03

- First release: library, albums, people (face recognition), places, favorites, ratings, semantic search and text recognition
