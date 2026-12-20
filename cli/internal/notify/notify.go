// Package notify shows a desktop notification: osascript on macOS, notify-send on Linux, a PowerShell toast on
// Windows. Text is passed as data (arguments or environment), never spliced into a script.
package notify

import (
	"os"
	"os/exec"
	"runtime"
)

// Send shows a notification and reports whether it could.
func Send(title, message string) error {
	switch runtime.GOOS {
	case "darwin":
		// The script reads its text from argv, so quotes in the message can't change the script.
		script := `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`
		return exec.Command("osascript", "-e", script, title, message).Run()
	case "windows":
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", windowsToast)
		cmd.Env = append(os.Environ(), "PRIVATIZE_TITLE="+title, "PRIVATIZE_MESSAGE="+message)
		return cmd.Run()
	default:
		return exec.Command("notify-send", "--app-name=Privatize", title, message).Run()
	}
}

const windowsToast = `
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
$t = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$x = $t.GetElementsByTagName('text')
$x.Item(0).AppendChild($t.CreateTextNode($env:PRIVATIZE_TITLE)) > $null
$x.Item(1).AppendChild($t.CreateTextNode($env:PRIVATIZE_MESSAGE)) > $null
$n = [Windows.UI.Notifications.ToastNotification]::new($t)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe').Show($n)
`
