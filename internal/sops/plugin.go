// Package sops is the plugin: the secret backend sops, for SOPS files
// encrypted with age (sidera's .specs/sidera-secret-sources.md §6).
package sops

import (
	"github.com/dihedron/sidera-sops-plugin/pkg/metadata"
	"github.com/dihedron/sidera/pkg/sdk"
)

// Plugin is the plugin that sidera starts, in the root of the project.
func Plugin() *sdk.Plugin {
	s := &source{}
	return &sdk.Plugin{
		Name:    "sops",
		Version: metadata.VersionMajor + "." + metadata.VersionMinor + "." + metadata.VersionPatch,
		Sidera:  "[0.13.0,)",
		Doc:     "Resolves sops: secret references from SOPS files encrypted with age.",
		Config:  sdk.Settings[settings](s.configure),
		Secrets: s,
	}
}
