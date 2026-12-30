# How to use CDR to Affinity

## Install

1. Run `CDR to Affinity.exe`. It is not signed, so Windows may show "Windows protected your PC". Choose **More info**, then **Run anyway**.
2. Click **Install**. The program copies itself to `%LOCALAPPDATA%\Programs\CDR to Affinity` and adds itself to the **Open with** menu, for your Windows user only.
3. Choose what double-click does. Windows lets only you decide this.
   - **Windows 11:** click **Open Windows Settings**, click `.cdr`, choose **CDR to Affinity**, then **Set default**.
   - **Windows 10:** right-click any CDR file, choose **Open with > Choose another app > CDR to Affinity**, tick **Always use this app**, and click **OK**.

You can also use the program without installing it: drop CDR files on the exe, or run it and click **Open a CDR file**.

## Open a drawing

Use any of these:

- Double-click the CDR file (after the steps above).
- Right-click it and choose **Open with > CDR to Affinity**.
- Select several files and drop them on the program.

A normal drawing takes a second or two; a very large one takes longer and shows a progress window. Then Affinity shows its **PDF Options** window. The standard choices are right, so click **OK**. Documents you already have open in Affinity stay open.

### Save your work

The converted PDF is a working copy, kept in the `CDR to Affinity` folder in your user folder. In Affinity, use **File > Save As** to save the drawing as an Affinity file where you want it.

The program deletes its own PDFs after 30 days. It never deletes or overwrites a PDF that you changed, or any other file in that folder.

## Artwork outside the page

CorelDRAW shows artwork that lies beside the page; Affinity hides it. When a drawing has such artwork, the program enlarges the page so that everything is visible. Sizes and positions stay exact. The outline of the original page is on a hidden layer named **CorelDRAW page**.

To keep CorelDRAW's page size instead, run the program and click **Artwork outside the page: shown**. Click it again to change back. With the original page size, you can still see everything in Affinity by turning off **View > Clip to Canvas**.

## Cut lines and spot colours

`CutContour` and other named spot colours keep their exact names, in outlines and in fills. In Affinity, select a cut line and look at its stroke colour to check the name. When you export for the cutter, use a PDF setting that keeps spot colours, and make a small test cut before the first real job.

An outline of zero width becomes 0.25 pt, because it could otherwise be invisible.

## Notes about differences

When something could not be converted exactly, the program tells you after opening the file. Tick **Don't show this again** to stop these notes. To get them back, run the program and tick **Tell me when something could not be converted exactly**.

## Remove the program

Run it and click **Remove**. This removes the menu entries, the installed copy and the PDFs it made. Your CDR files, and anything you saved yourself, stay.

## Command line

```
"CDR to Affinity.exe" file.cdr [more.cdr ...]        convert and open in Affinity
"CDR to Affinity.exe" --convert in.cdr out.pdf       convert only, no window
"CDR to Affinity.exe" --install
"CDR to Affinity.exe" --uninstall
```

Options: `--quiet` (no windows), `--lang en` or `--lang el`, `--version`. The windows are in Greek when Windows itself is in Greek, and in English otherwise.

To convert a whole folder, in PowerShell:

```powershell
Get-ChildItem *.cdr | ForEach-Object {
  Start-Process ".\CDR to Affinity.exe" -Wait -ArgumentList '--convert', "`"$($_.FullName)`"", "`"$($_.DirectoryName)\$($_.BaseName).pdf`""
}
```

## Problems and solutions

| What you see | What to do |
|---|---|
| Double-click still opens CorelDRAW | Repeat step 3 of **Install**. |
| The page in Affinity looks empty | The artwork is outside the page. Run the program and make sure it says **Artwork outside the page: shown**, then open the CDR again. |
| Text has a different font | The font is not installed. Install it and open the CDR again. |
| "Affinity was not found" | Install Affinity. The PDF was still made; the message says where it is. |
| Cut lines are hard to see | They are thin. Zoom in. |
| A huge drawing is slow or fails | Close other programs. A 1.36 GB drawing needed about 7 GB of memory to convert and about 10 GB in Affinity. |
| The file was saved by a CorelDRAW that is too old | Open the file in CorelDRAW and save it in a newer version. |
| Something looks wrong | Compare it with [the list of limits](LIMITS.md). |
