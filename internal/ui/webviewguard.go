package ui

// webviewErrorMark starts the message Wails writes to the standard logger just
// before it ends the process because a WebView2 did not start
// (webviewguard_windows.go). TestWebviewErrorMark checks it against Wails.
const webviewErrorMark = "[WebView2 Error] "
