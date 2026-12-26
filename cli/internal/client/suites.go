package client

import (
	"path/filepath"
	"strings"
)

// CloudNativeSuiteKind enumerates all six Kanri cloud-native suites plus shortcuts.
type CloudNativeSuiteKind string

const (
	SuiteDoc        CloudNativeSuiteKind = "doc"
	SuiteForm       CloudNativeSuiteKind = "form"
	SuiteBitable    CloudNativeSuiteKind = "bitable"
	SuiteSheet      CloudNativeSuiteKind = "sheet"
	SuiteWhiteboard CloudNativeSuiteKind = "whiteboard"
	SuiteMindNote   CloudNativeSuiteKind = "mindnote"
	SuiteShortcut   CloudNativeSuiteKind = "shortcut"
	SuiteFile       CloudNativeSuiteKind = "file"
)

// ClassifyCloudSuite maps Kanri cloud-native extensions and previewKinds to canonical suite kinds.
func ClassifyCloudSuite(name, previewKind string) CloudNativeSuiteKind {
	switch strings.ToLower(strings.TrimSpace(previewKind)) {
	case "doc", "markdown":
		return SuiteDoc
	case "form":
		return SuiteForm
	case "bitable":
		return SuiteBitable
	case "sheet":
		return SuiteSheet
	case "whiteboard", "board":
		return SuiteWhiteboard
	case "mindnote":
		return SuiteMindNote
	case "shortcut":
		return SuiteShortcut
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".kdoc":
		return SuiteDoc
	case ".kform":
		return SuiteForm
	case ".kbase":
		return SuiteBitable
	case ".ksheet":
		return SuiteSheet
	case ".kboard":
		return SuiteWhiteboard
	case ".kmind":
		return SuiteMindNote
	default:
		return SuiteFile
	}
}
