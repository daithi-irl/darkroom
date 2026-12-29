# darkroom manual

`darkroom` helps you work through a pile of photos and videos, describe and tag them, and file them under names that hold those details. The names are the permanent record, so you never depend on this tool to read your own collection.

> **About this project:** this tool was vibe coded with Claude as an experiment. Try it on copies of your photos first, and keep a backup.

- [Set up](#set-up)
- [Everyday use](#everyday-use)
- [The review screen](#the-review-screen)
- [How files are named and filed](#how-files-are-named-and-filed)
- [Finding photos](#finding-photos)
- [Fixing mistakes](#fixing-mistakes)
- [Managing tags, people and albums](#managing-tags-people-and-albums)
- [Importing without the review screen](#importing-without-the-review-screen)
- [How your files are kept safe](#how-your-files-are-kept-safe)
- [Moving to a new computer](#moving-to-a-new-computer)
- [Dates](#dates)
- [Limits](#limits)
- [Troubleshooting](#troubleshooting)
- [Command list](#command-list)

## Set up

### 1. Install

You need Go to build the tool, and ExifTool to read dates and locations. On a Mac with Homebrew:

```bash
brew install go exiftool
```

Then, in the folder with the source code:

```bash
go build -o darkroom .
```

This makes one file, `darkroom`. To run it from any folder, move it somewhere on your `PATH`:

```bash
sudo mv darkroom /usr/local/bin/
```

If you skip that, type `./darkroom` instead of `darkroom` in the source folder.

### 2. Choose your folders

Add these lines to `~/.zshrc`, using any locations you like, then open a new terminal window:

```
export PHOTO_INBOX="$HOME/Pictures/inbox"
export PHOTO_TRASH="$HOME/Pictures/2del"
export PHOTO_LIBRARY="$HOME/Pictures/Library"
```

| Setting | What it holds |
|---|---|
| `PHOTO_INBOX` | Photos waiting for you to review |
| `PHOTO_TRASH` | Originals that have been copied, plus rejects. You empty it yourself |
| `PHOTO_LIBRARY` | Your organised collection |

They must be separate folders, with none inside another. To check them, and create any that are missing:

```bash
darkroom config
```

### 3. Allow control of Preview

The first time photos open, macOS asks whether your terminal may control Preview, and later QuickTime Player for videos. Allow both, so that the tool can close each photo when you move on.

## Everyday use

1. **Copy photos into your inbox.** Subfolders are fine. Copy the originals from the phone or camera: messaging apps often strip dates and locations.
2. **See what is there** (optional; this changes nothing):

   ```bash
   darkroom scan
   ```

3. **Review them:**

   ```bash
   darkroom review
   ```

4. **Check the results** in your library, then empty the `PHOTO_TRASH` folder when you are happy.

You can stop at any time. Whatever you have not filed stays in the inbox for next time.

## The review screen

The tool splits the inbox into likely events and shows one at a time. The event's photos open in Preview while the terminal shows their details. What you type applies to every photo in the event.

A quick way through:

1. Press `e` and type a description, then Enter.
2. Type tags separated by commas, such as `italy, new york`. Press Tab to complete one you have used before. Press Enter to move on.
3. Do the same for people and the album. To say how someone is related to you, add it after a colon, such as `june: sister family, tom`. Then press Enter, or press Esc when you have finished typing.
4. Check the new name shown at the bottom, then press Enter to save.

### Keys

| Key | What it does |
|---|---|
| Enter | Save: file these photos |
| `e` | Edit, starting with the description |
| `t` / `d` | Go straight to the tags / the date |
| `r` | Repeat the details you saved last |
| `p` | Add the nearest town and country as tags |
| `o` | Go through this event one photo at a time |
| `g` | Go back to the whole event |
| `v` | Play this event's videos (up to 4) |
| `s` / `b` | Skip to the next / go back |
| `x` | Reject: set aside without filing (press twice) |
| `a` | Accept dates that are only guesses |
| `u` | Undo the last save or rejection |
| `q` | Quit |

While typing: Enter goes to the next field, Shift+Tab goes back, Tab completes a word, and Esc finishes.

### Good to know

- **"new:"** beside tags or people marks words you have not used before. It is a handy check for typing mistakes.
- **Photos you have already named:** if a name is in [this format](#how-files-are-named-and-filed), such as `2020-10-25 colosseum -- rome @june.jpg`, its description, tags and people are filled in for you. For an event, you see what all its photos share, and each photo keeps the rest of its own.
- **"already in the library":** an identical file is there with the same details, so saving only sets the original aside. Change any detail, or type an album, and it is filed as normal. The other copy stays where it is.
- **Mixed events:** if only a few photos differ, type the shared details first, then press `o`. Each photo starts with those details.
- **Large events:** Preview opens the first 40 photos. Press `o` to see every one.
- **Events split in the wrong places:** a new event starts after 6 quiet hours or a 50 km jump. Change the time with `darkroom review --gap 24h`.
- **One folder at a time:** `darkroom review ~/Pictures/inbox/old-phone`
- **Without opening anything:** `darkroom review --no-view`

## How files are named and filed

```
2025-12-12_143205 pompeii graffiti -- historical italy @june @mary-smith.heic
```

| Part | Meaning |
|---|---|
| `2025-12-12_143205` | When it was taken: 12 December 2025, 14:32:05 |
| `pompeii graffiti` | Description |
| `--` | Separates the description from the tags |
| `historical italy` | Tags. Longer ones use hyphens: `new-york` |
| `@june @mary-smith` | People |

- Names are lowercase, and characters that some systems reject are removed.
- A date can be partial: `1998` or `1998-07`.
- A number after the time, such as `143205-2`, separates photos that would otherwise share a name.
- Names can be up to 255 bytes. If yours is too long, the tool says so and never cuts anything off.

Photos go into a folder for their month, or into an album:

```
Library/2025/2025-12/                 photos with no album
Library/2025/2025-12 italy-trip/      an album
```

**Album or tag?** If it is an event, make it an album. If it describes the photo, make it a tag. A theme that spans years, such as `family-portraits`, works best as a tag, because each photo has only one album.

Using an album name again adds to the existing album if it is within a month. To choose one exactly, include its date: `2025-12 italy-trip`.

## Finding photos

```bash
darkroom search graffiti
```

Words can match any detail, including the camera. The start of a word is enough, and accents are ignored. Add options to narrow it down; every one must match:

```bash
darkroom search --tag italy --person june --from 2025-01 --to 2025
```

```bash
darkroom search --near "london, canada" --within 20
```

| Option | Finds |
|---|---|
| `--tag` | That tag, on the photo or on [someone in it](#tags-on-people). Repeat for more than one |
| `--person` | That person. Repeat for more than one. They can be found by any [alias](#other-names-such-as-online-handles) |
| `--relation` | Someone with that [relationship to you](#how-people-are-related-to-you). Repeat for more than one |
| `--person-tag` | Someone with that tag, ignoring tags on the photo itself. Repeat for more than one |
| `--album` | Albums whose name contains this |
| `--from`, `--to` | Dates, such as `2025`, `2025-01` or `2025-01-31`. Both ends are included |
| `--type` | `photo` or `video` |
| `--near`, `--within` | Photos near a town or a `latitude,longitude`, within so many km (normally 10) |
| `--limit` | How many to list (normally 50; 0 for all) |

Results are numbered. Use the numbers to open photos, or to see every detail:

```bash
darkroom open 3
```

```bash
darkroom open 2-5
```

```bash
darkroom show 3
```

`darkroom open all` opens everything listed. Photos opened this way stay open until you close them.

## Fixing mistakes

**Undo.** In the review screen, press `u`. Later, run:

```bash
darkroom undo
```

It shows the latest change and asks first. Run it again to go back further, or use `darkroom undo --list` to see recent changes. Undoing an import returns the originals to the inbox and moves the library copies to `undone` inside your `PHOTO_TRASH` folder. If you have already emptied that folder, the library copy goes back to the inbox instead. A rejected photo has no library copy, so it cannot be brought back once that folder is emptied.

**Correct a filed photo.** Search for it, then use its number:

```bash
darkroom edit 3 --desc "temple of apollo" --tag ruins --untag food --person june
```

**Change the date.** This replaces the whole date, including any time:

```bash
darkroom edit 3 --date 1998-07
```

A photo in a month's folder moves to the folder for its new date. One in an album stays in the album. If you give several photos the same date, they are numbered in their current order.

**Change the album.** This moves the photos to an album, which is created if it is new:

```bash
darkroom edit 2-5 --album italy-trip
```

To take photos out of an album, use `--album ""`. They go back to their month's folder.

`darkroom undo` reverses all of these. You can also rename or move files in Finder, keeping to the format above; the next search picks it up, but undo does not know about it.

## Managing tags, people and albums

```bash
darkroom tags list
```

| Command | What it does |
|---|---|
| `darkroom tags add <tag>...` | Adds suggestions before you first use them |
| `darkroom tags rename <old> <new>` | Renames a tag on every photo and person |
| `darkroom tags merge <from> <into>` | Combines two tags, such as `italia` into `italy` |
| `darkroom tags remove <tag>` | Takes a tag off every photo and person. The photos stay |

`darkroom people` has the same commands. `darkroom albums` lists your albums; to rename one, rename its folder in Finder and keep the date at the front.

These commands rename files, so they show examples and ask first. `darkroom undo` reverses them.

### How people are related to you

While reviewing photos, type it after the person's name. Put spaces between relationships and commas between people:

```
june: sister family, tom: cousin
```

It is saved with the photos, and you only need to say it once. `--person "june: sister family"` does the same for `darkroom import` and `darkroom edit`. To add someone before they are on any photo:

```bash
darkroom people add june --relation sister --relation family
```

These add to what is already there. To replace it instead:

```bash
darkroom people set june sister family
```

`darkroom people list` shows the relationships, and `darkroom people set june --clear` removes them. Then you can search by relationship:

```bash
darkroom search --relation family
```

To find photos showing both a friend and a cousin, use `--relation friend --relation cousin`.

If you search for a person or relationship the tool does not know, it says so and suggests close matches, such as `june-smith` for `june`. People on your photos can always be found, even if they are not in `people.txt`.

### Other names, such as online handles

Give someone as many aliases as you like:

```bash
darkroom people alias june junebug jb_92
```

Searching for any of those names now finds photos of June:

```bash
darkroom search --person jb_92
```

`darkroom search junebug` works too, and so does typing an alias when you add people to photos. Photos are always filed under the person's own name, so adding an alias never renames anything.

Capitals do not matter, and spaces and underscores are kept as hyphens, so `JB_92` is listed as `jb-92`. You can still type it either way.

To remove an alias, add `--remove`:

```bash
darkroom people alias june jb_92 --remove
```

Two people cannot share an alias. If you have already tagged photos with someone's handle, combine the two first with `darkroom people merge junebug june`, then add the alias.

### Tags on people

People and photos share the same tags, so a tag can describe either:

```bash
darkroom people tag june hiker dublin
```

Then this finds photos tagged `hiker` as well as every photo showing June:

```bash
darkroom search --tag hiker
```

To leave out photos that only have the tag themselves, use `--person-tag hiker` instead.

`darkroom tags list` shows how many photos have each tag, and which people do. `darkroom tags rename`, `merge` and `remove` change a tag on photos and people together, and one `darkroom undo` reverses both. Tab completes the same tags whichever you used them on.

`darkroom people list` shows each person's tags after `--`. To remove some, add `--remove`:

```bash
darkroom people tag june dublin --remove
```

A tag with a space needs quotes: `"board games"` becomes `board-games`.

### The people.txt file

Relationships, aliases and which tags people have are kept in `people.txt` at the top of your library. You can edit it in any text editor. Aliases go in brackets after the name, tags go after ` -- `, and lines starting with `#` are notes:

```
# My people
june (junebug, jb-92): sister, family -- hiker, dublin
mary-smith: friend, best-friend
tom -- hiker
```

Renaming, merging or removing a person updates this file too, and `darkroom undo` reverses it. If you have edited the file since, undo leaves it alone and says so.

## Importing without the review screen

To give the same details to a file or a whole folder:

```bash
darkroom import ~/Pictures/inbox/pompeii --desc "pompeii graffiti" --tag italy --person june --album italy-trip --dry-run
```

`--dry-run` shows the new names without copying anything. Remove it to go ahead.

| Option | What it does |
|---|---|
| `--date 1998-07` | Uses this date instead of the detected one |
| `--shift 1h` | Corrects a camera clock that was wrong. Also `--shift=-30m` or `--shift 365d` |
| `--accept-dates` | Uses uncertain dates as they are |

## How your files are kept safe

- Each file is copied, read back and compared with the original. Only then does the original leave the inbox.
- An existing file is never overwritten.
- The tool does not delete your photos. It moves them to `PHOTO_TRASH`, which only you empty. If that folder is on a different disk, the move is a checked copy followed by removing the original.
- If an import is interrupted, run it again. It carries on where it stopped.
- **Exact duplicates** anywhere in the inbox are set aside. So are photos already in the library, unless you give them details that the library copy does not have. Everything inside the library folder counts, so keep backups somewhere else. Resized or re-saved versions are different files, so they are kept.
- **Live Photos and RAW+JPEG pairs** stay together under one name.

**This is not a backup.** Keep a second copy of your library somewhere else.

## Moving to a new computer

Copy the whole library folder, install the tool and set `PHOTO_LIBRARY` to the new location. There is nothing to export.

**Take `people.txt` with you.** It is the one thing that cannot be rebuilt from your photos: they show that June is there, not that she is your sister or what she calls herself online. It is at the top of the library, so it comes along when you copy the whole folder.

Descriptions, dates, tags and people are in the filenames, and albums are the folder names. **Keep the year and album folders**: if you put every photo in one folder, you lose the albums.

The library also has a hidden `.photo` folder. If it is lost or not copied, the tool makes a new one:

| In `.photo` | If it is lost |
|---|---|
| Search index | Rebuilt from your photos by the next search. The first search is slower |
| Tags and people in use | Nothing is lost. They are read from the filenames |
| Tags and people you added but never used | Lost. Add them again |
| History (`journal.jsonl`) | Lost. You cannot undo earlier changes or look up original filenames |

Copying the library folder itself includes `.photo`. Selecting the folders inside it in Finder does not, because Finder hides it. Undo also needs your inbox and trash folders in their old locations, so run any undo before you move.

## Dates

The tool uses the first of these it finds, and shows which one it was:

1. The moment recorded by the camera
2. A video's own date
3. A date in the original filename, such as `IMG_20140312_143205`
4. The date a photo was scanned or saved
5. The date the file was last modified

The last two are only guesses, marked **DATE UNCERTAIN**. Press `a` to accept them, or `d` to type a date.

The date field takes `1998`, `1998-07`, `1998-07-04` or `1998-07-04_143205`. To correct a camera clock that was wrong, type a change such as `+1h`, `-30m` or `+365d`. It applies to every photo in the event.

## Limits

- **Some videos taken abroad** record only UTC. The tool converts those using this computer's time zone, so they may be hours out. They are marked "converted from UTC".
- **Every photo needs at least a year.** Give your best guess for undated scans.
- **iPhone edits** kept in separate `.AAE` files are left in the inbox. Export the edited photo if you want to keep the edit.
- **Apple Photos libraries** are skipped, because changing files inside them can damage them. Export the photos first.
- **Place names** come from a built-in list of towns with about 1,000 people or more, using mostly local or English names. Nothing about your photos is sent online.
- **Finder tags** on originals are not copied to the library.

### Linux

Everything works the same, except that photos open in your desktop's default app and the tool cannot close them. To let it close them, name a viewer:

```
export PHOTO_VIEWER="feh"
```

Install ExifTool with your package manager. On Debian and Ubuntu it is `libimage-exiftool-perl`.

## Troubleshooting

| Message or problem | What to do |
|---|---|
| `not set: PHOTO_...` | Add the settings to `~/.zshrc`, then open a new terminal window |
| `macOS blocked control of Preview` | Allow your terminal in System Settings > Privacy & Security > Automation |
| `did not answer` | Look for a macOS permission question behind other windows |
| `has unsaved edits in Preview` | Save or undo your edits in Preview, then try again |
| `changed while importing` | The file was edited after the scan. Quit, then start the review again |
| `already changing this library in another window` | Finish or close the other `darkroom` command |
| `file in the library not searched` | Its name is not in the photo format. Rename it to match |
| Search results look wrong | Run `darkroom reindex` to rebuild the index from the filenames |

## Command list

| Command | Purpose |
|---|---|
| `darkroom config` | Check and create your folders |
| `darkroom scan` | See what is in the inbox. Add `--files` for every file |
| `darkroom review` | Go through the inbox |
| `darkroom import` | File photos without the review screen |
| `darkroom search` | Find photos |
| `darkroom open`, `darkroom show` | Open photos, or show their details |
| `darkroom edit` | Change details of filed photos |
| `darkroom tags`, `darkroom people`, `darkroom albums` | See and manage your words |
| `darkroom people set` | Say how someone is related to you |
| `darkroom people alias` | Add other names for someone, such as an online handle |
| `darkroom people tag` | Add tags to a person, such as `hiker` |
| `darkroom undo` | Reverse the latest change |
| `darkroom reindex` | Rebuild the search index |
| `darkroom view`, `darkroom parse` | Open any image, or explain any filename |

Add `--help` to any command for all its options.
