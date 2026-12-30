# How to use CDR to Affinity

[Ελληνικά](USER-GUIDE.el.md)

## Install

1. Run `CDR to Affinity.exe`. It is not signed, so Windows may show "Windows protected your PC". Choose **More info**, then **Run anyway**.
2. Click **Install**. The program copies itself to `%LOCALAPPDATA%\Programs\CDR to Affinity` and adds itself to the **Open with** menu, for your Windows user only.
3. Choose what double-click does. Windows lets only you decide this.
   - **Windows 11:** click **Open Windows Settings**, click `.cdr`, choose **CDR to Affinity**, then **Set default**.
   - **Windows 10:** right-click any CDR file, choose **Open with > Choose another app > CDR to Affinity**, tick **Always use this app**, and click **OK**.

You can also use the program without installing it: drop CDR files on the exe, or run it and click **Open a CDR file**.

## Update from an older version

1. [Download the new program](https://github.com/papaman/affinity-cdr-import/raw/main/download/CDR%20to%20Affinity.exe).
2. Run the file you downloaded, not the installed program.
3. Click **Install again**. This puts the new version in place of the old one.

If CDR to Affinity already opens your CDR files on double-click, that stays so. The program then shows no message: its first window simply comes back, and you can close it. The page size setting stays too. If you had turned off the notes in version 1.0, turn off the check report once more.

## Open a drawing

Use any of these:

- Double-click the CDR file (after the steps above).
- Right-click it and choose **Open with > CDR to Affinity**.
- Select several files and drop them on the program.

A normal drawing takes a second or two; a very large one takes longer and shows a progress window. Then Affinity shows its **PDF Options** window. The standard choices are right, so click **OK**. Documents you already have open in Affinity stay open.

### Save your work

The converted PDF is a working copy, kept in the `CDR to Affinity` folder in your user folder. In Affinity, use **File > Save As** to save the drawing as an Affinity file where you want it.

The program deletes its own PDFs after 30 days. It never deletes or overwrites a PDF that you changed, or any other file in that folder.

## Convert a whole folder

Run the program and click **Convert a folder**, or drop a folder on it. If there are drawings in subfolders, it asks whether to convert them too.

- The PDFs go to a new folder, `PDF for Affinity`, inside the folder you chose, with the same names and subfolders. They do not open in Affinity by themselves, and the program never deletes them.
- A drawing that already has a newer PDF there is left out. So you can click **Cancel** at any time, and convert the folder again to go on.
- No existing PDF is replaced. If you changed a drawing since its last PDF, the new one is named `name (2).pdf`.
- A drawing that cannot be converted does not stop the others.
- `Backup_of_` files are left out when the drawing itself is in the same folder: they are older versions that CorelDRAW keeps. Hidden folders and links are left out too.
- `Check report.txt`, in the same new folder, lists what failed and what to check in the drawings of this run. Read it before you print or cut. Click **Open the check report** at the end to see it. The report of a later run is named `Check report (2).txt`, and so on.

The program stops when less than 100 MB is free on the disk.

## Artwork outside the page

CorelDRAW shows artwork that lies beside the page; Affinity hides it. When a drawing has such artwork, the program enlarges the page so that everything is visible. Sizes and positions stay exact. The outline of the original page is on a hidden layer named **CorelDRAW page**.

To keep CorelDRAW's page size instead, run the program and click **Artwork outside the page: shown**. Click it again to change back. With the original page size, you can still see everything in Affinity by turning off **View > Clip to Canvas**.

## Cut lines and spot colours

`CutContour` and other named spot colours keep their exact names, in outlines and in fills. In Affinity, select a cut line and look at its stroke colour to check the name. When you export for the cutter, use a PDF setting that keeps spot colours, and make a small test cut before the first real job.

An outline of zero width becomes 0.25 pt, because it could otherwise be invisible.

## The check report

After opening a file, the program tells you what to check before you print or cut:

- the cut lines it found, such as `CutContour 128` (128 objects with that outline), or that there are none
- cut lines whose name is spelled differently from `CutContour`, such as `Cut Contour` or `cutcontour`: the cutter may not know them
- fonts that are not installed, and what replaced them
- cut colours that are used only as a fill, or on a hidden or non-printing layer
- anything that was not converted exactly

The program knows a cut line by the name of its spot colour: names that begin with `CutContour`, and other usual ones such as `Kiss Cut`, `Dieline` or `Crease`. A spot colour outline with another name is not counted as a cut line, but its colour is in the details.

If there is something to check, a window appears at the right side of the screen and stays until you close it. **Show details** lists all spot colours, the number of pages and the CorelDRAW version. If all is well, a small note with the cut lines appears in the lower right corner. It goes away after 10 seconds, or when you click it, and does not interrupt your typing.

Several files opened together give one window, with a line for each file.

Tick **Don't show this again** to stop the report and the small note. Files that fail to open are still reported. To get the report back, run the program and tick **Show the check report after opening a file**.

The report is a help, not a proof. Compare important jobs with the original.

## Settings

Run the program without a file to see its settings. They are for your Windows user only.

| Setting | What it does |
|---|---|
| **Show the check report after opening a file** | Turns the report and the small note on or off. |
| **Artwork outside the page: shown** or **hidden** | The button shows the present state. Click it to change. It counts for folders too. |
| **Use for double-click** | Shows how to make this program open your CDR files. You see it only when the program is installed and does not do this yet. |

## Remove the program

Run it and click **Remove**. This removes the menu entries, the installed copy, the settings, and the PDFs in the `CDR to Affinity` folder in your user folder, except those you changed. Your CDR files, the `PDF for Affinity` folders, and anything you saved yourself, stay.

## Command line

```
"CDR to Affinity.exe" file.cdr [more.cdr ...]        convert and open in Affinity
"CDR to Affinity.exe" --convert in.cdr out.pdf       convert only, no window
"CDR to Affinity.exe" --batch folder [output folder] [--subfolders]
"CDR to Affinity.exe" --install
"CDR to Affinity.exe" --uninstall
```

`--convert` prints the check report as text (standard error). Options: `--quiet` (no windows, no report), `--lang en` or `--lang el`, `--version`. The windows are in Greek when Windows itself is in Greek, and in English otherwise.

`--batch` converts all drawings in the folder, and with `--subfolders` those in its subfolders too. Without an output folder, the PDFs go to `PDF for Affinity` inside the folder. `Check report.txt` is written there, also with `--quiet`. For example, in PowerShell:

```powershell
Start-Process -Wait ".\CDR to Affinity.exe" '--batch "D:\Drawings" "D:\PDF" --subfolders'
```

`--batch` gives exit code 0 when all went well, 1 when a file failed or the disk is full, 2 when the command is wrong, and 3 when it was stopped. The command prompt does not wait for the program; in PowerShell, use `Start-Process -Wait`.

## Problems and solutions

| What you see | What to do |
|---|---|
| Double-click still opens CorelDRAW | Repeat step 3 of **Install**. |
| The page in Affinity looks empty | The artwork is outside the page. Run the program and make sure it says **Artwork outside the page: shown**, then open the CDR again. |
| Text has a different font | The font is not installed. Install it and open the CDR again. |
| The check report no longer appears | Run the program and tick **Show the check report after opening a file**. |
| "Affinity was not found" | Install Affinity. The PDF was still made; the message says where it is. |
| Cut lines are hard to see | They are thin. Zoom in. |
| A huge drawing is slow or fails | Close other programs. A 1.36 GB drawing needed about 7 GB of memory to convert and about 10 GB in Affinity. |
| The file was saved by a CorelDRAW that is too old | Open the file in CorelDRAW and save it in a newer version. |
| Something looks wrong | Compare it with [the list of limits](LIMITS.md). |

## Not yet proven

- PowerClips, transparency and files of CorelDRAW 2025 and 2026 are tested only with made-up files, never with real drawings.
- Folder conversion ran on Windows 11 with `--batch`. The new windows ran only in Wine, not yet on a real Windows PC.
