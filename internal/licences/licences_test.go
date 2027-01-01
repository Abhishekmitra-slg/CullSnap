package licences

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name, text, want string
	}{
		{"mit", "Permission is hereby granted,\nfree of charge, to any person", "MIT"},
		{"apache", "Apache License\n Version 2.0, January 2004", "Apache-2.0"},
		{"isc", "Permission to use, copy, modify, and/or distribute", "ISC"},
		{"bsd 2", "Redistribution and use in source and binary forms", "BSD-2-Clause"},
		{"bsd 3", "Redistribution and use in source and binary forms ... Neither the name of", "BSD-3-Clause"},
		{"both", "Permission is hereby granted, free of charge. Apache License, Version 2.0", "MIT AND Apache-2.0"},
		{"gpl", "GNU GENERAL PUBLIC LICENSE Version 3", ""},
		{"lgpl", "GNU LESSER GENERAL PUBLIC LICENSE", ""},
		{"unknown", "All rights reserved.", ""},
		{"gpl in mixed case", "Permission is hereby granted, free of charge, or under the GNU General Public License", ""},
		{
			"the mpl's secondary licences",
			"Mozilla Public License 2.0. \"Secondary License\" means either the GNU General Public License, Version 2.0,\n" +
				"the GNU Lesser General Public License, Version 2.1, the GNU Affero General Public License, Version 3.0,\n" +
				"or any later versions of those licenses.",
			"MPL-2.0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := classify(tt.text)
			if tt.want == "" {
				require.ErrorIs(t, err, errUnknownLicence)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestEntryNeedsALicenceFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "NOTICE"), []byte("notice"), 0o600))
	_, err := entry(module{path: "example.com/x", dir: dir})
	require.ErrorContains(t, err, "no licence file")
}

func TestEntryReadsTheLicencesOfLinkedParts(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		file := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o700))
		require.NoError(t, os.WriteFile(file, []byte(text), 0o600))
	}
	write("LICENSE", "Permission is hereby granted, free of charge")
	write("internal/LICENSE", "Apache License Version 2.0")
	write("internal/deep/LICENSE.txt", "Permission to use, copy, modify, and distribute")
	write("unused/LICENSE", "GNU GENERAL PUBLIC LICENSE")
	m := module{path: "example.com/x", dir: dir, packages: []string{dir, filepath.Join(dir, "internal", "deep")}}

	got, err := entry(m)
	require.NoError(t, err)
	require.Equal(t, "MIT AND Apache-2.0 AND ISC", got.License)
	require.Contains(t, got.Text, "For the part in internal/deep:")
	require.NotContains(t, got.Text, "GNU")

	write("internal/NOTICE", "Also under the GNU Lesser General Public License")
	_, err = entry(m)
	require.ErrorIs(t, err, errUnknownLicence)
}

// Fails when a dependency was added, removed or updated without renewing the
// list: go run ./tools/golicences
func TestTheListIsUpToDate(t *testing.T) {
	root := filepath.Join("..", "..")
	entries, err := Collect(context.Background(), root)
	require.NoError(t, err)
	want, err := Encode(entries)
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Join(root, Target))
	require.NoError(t, err)
	require.True(t, bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want),
		"%s is out of date: run go run ./tools/golicences", Target)
}
