// Package appversion decides whether a client build is still allowed to run.
//
// The Manager ships as a native app that people keep open for weeks, so an old
// copy can outlive several server releases. Three states matter and they are
// genuinely different:
//
//   - current: nothing to say.
//   - outdated: a newer build exists. Worth telling, not worth interrupting.
//   - deprecated: still works, but is known to be missing something the server
//     now assumes. A warning the user can dismiss and keep working through.
//   - unsupported: too old to be trusted against this server. The app refuses
//     to open rather than failing in some unpredictable place later.
//
// The policy lives on the server, not in the app, which is the whole point: an
// app too old to be safe is also too old to have been told about itself.
package appversion

import (
	"fmt"
	"strconv"
	"strings"
)

// Status is what the server says about a particular client build.
type Status string

const (
	StatusCurrent     Status = "current"
	StatusOutdated    Status = "outdated"
	StatusDeprecated  Status = "deprecated"
	StatusUnsupported Status = "unsupported"
)

// Policy is the set of thresholds this server enforces.
//
// Expressed as the versions themselves rather than as a list of every known
// build, so a client the server has never heard of still gets a correct answer
// by comparison.
type Policy struct {
	// Latest is the newest build available. Anything below it is outdated.
	Latest string
	// MinSupported refuses anything older. Empty means nothing is refused,
	// which is the right default: a server with no opinion must not lock
	// people out by accident.
	MinSupported string
	// MinRecommended warns below this point. Empty means no warning.
	MinRecommended string
	// DownloadURL is where a new build comes from, so the message can offer
	// the fix rather than only naming the problem.
	DownloadURL string
}

// Report is the answer for one client.
type Report struct {
	Status   Status `json:"status"`
	Latest   string `json:"latest,omitempty"`
	Download string `json:"downloadUrl,omitempty"`
	// Message is written server-side so the reason can change without shipping
	// a new client, which matters most for the clients that cannot be shipped
	// to because they are the old ones.
	Message string `json:"message,omitempty"`
}

// Evaluate answers for one client version.
//
// An unparseable or absent client version is treated as current rather than as
// unsupported. Refusing to start is the most destructive thing this package can
// do, and doing it because a version string had an unexpected shape would take
// the app away from someone over a formatting difference.
func Evaluate(clientVersion string, policy Policy) Report {
	client, ok := parse(clientVersion)
	if !ok {
		return Report{Status: StatusCurrent}
	}

	report := Report{Latest: policy.Latest, Download: policy.DownloadURL}

	if min, ok := parse(policy.MinSupported); ok && compare(client, min) < 0 {
		report.Status = StatusUnsupported
		report.Message = fmt.Sprintf(
			"This version of Dispatch (%s) is too old to run against this server. Update to %s to continue.",
			clientVersion, policy.Latest,
		)
		return report
	}

	if min, ok := parse(policy.MinRecommended); ok && compare(client, min) < 0 {
		report.Status = StatusDeprecated
		report.Message = fmt.Sprintf(
			"Dispatch %s is out of date and no longer fully supported. Update to %s when you can.",
			clientVersion, policy.Latest,
		)
		return report
	}

	if latest, ok := parse(policy.Latest); ok && compare(client, latest) < 0 {
		report.Status = StatusOutdated
		report.Message = fmt.Sprintf("Dispatch %s is available.", policy.Latest)
		return report
	}

	report.Status = StatusCurrent
	return report
}

// parse reads a dotted numeric version, ignoring any pre-release suffix.
//
// "0.1.0-dev" compares equal to "0.1.0" on purpose: a developer build of a
// version is that version for the purpose of "is this too old to run", and
// treating it as older would lock developers out of their own server.
func parse(value string) ([3]int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return [3]int{}, false
	}
	if index := strings.IndexAny(value, "-+"); index >= 0 {
		value = value[:index]
	}

	parts := strings.Split(value, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return [3]int{}, false
	}

	var out [3]int
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// compare returns -1, 0 or 1, comparing major then minor then patch.
func compare(a, b [3]int) int {
	for i := range a {
		switch {
		case a[i] < b[i]:
			return -1
		case a[i] > b[i]:
			return 1
		}
	}
	return 0
}
