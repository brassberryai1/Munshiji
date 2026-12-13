//go:build console

package main

// ---------- main menu ----------
func main() {
	say("==================================================")
	say("  HISAB CONNECTOR  (for the Tally PC)")
	say("==================================================")
	say("This program reads only this PC's Tally (localhost:9000).")
	say("It talks to Tally on this PC only. No internet connection.")
	say()
	say("IMPORTANT:")
	say("  - Never open port 9000 to the internet.")
	say("  - Never upload the created files to GitHub.")
	say()

	r := stdinReader
	for {
		say("What do you want to do?")
		say("  1. Read data from Tally (hisab-data.json)")
		say("  2. Read data from Tally, ENCRYPTED (with a password)")
		say("  3. Enter phone entries into Tally (after review)")
		say("  4. Test (diagnostics) - see what Tally is sending")
		say("  5. Try one shape (single request, no loop)")
		say("  6. Quit")
		ans := readLine(r, "Type a number (1-6): ")
		switch ans {
		case "1":
			exportData(false, "")
		case "2":
			pass := readLine(r, "Type a password (remember it; without it the data cannot be opened): ")
			if pass == "" {
				say("Password cannot be empty.")
				break
			}
			pass2 := readLine(r, "Type the password again: ")
			if pass != pass2 {
				say("The two passwords do not match. Try again.")
				break
			}
			exportData(true, pass)
		case "3":
			importEntries()
		case "4":
			runDiagnostics()
		case "5":
			tryOneShapeMenu()
		case "6":
			say("Closing. Bye!")
			return
		default:
			say("Type 1, 2, 3, 4, 5 or 6.")
		}
		say()
	}
}
