package test

import (
	"io/ioutil"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubCategoryField(t *testing.T) {
	tests := []struct {
		directory            string
		allowedSubcategories []string
	}{
		{directory: "resources", allowedSubcategories: []string{`"Next Gen"`, `"First Gen"`}},
		{directory: "data-sources", allowedSubcategories: []string{`"Next Gen"`, `"First Gen"`}},
		{directory: "ephemeral-resources", allowedSubcategories: []string{`"Next Gen"`, `"First Gen"`}},
		{directory: "guides", allowedSubcategories: []string{`""`}},
	}

	for _, tt := range tests {
		t.Run(tt.directory, func(t *testing.T) {
			files, err := ioutil.ReadDir(getAbsFilePath("../../docs/" + tt.directory))
			require.NoError(t, err)

			for _, file := range files {
				fileName := file.Name()
				filePath := getAbsFilePath("../../docs/" + tt.directory + "/" + fileName)
				readFile, err := ioutil.ReadFile(filePath)
				require.NoError(t, err)

				subcategory := frontmatterSubcategory(t, readFile)
				require.Containsf(t, tt.allowedSubcategories, subcategory, "docs/%s/%s has invalid frontmatter subcategory %s; expected one of: %s", tt.directory, fileName, subcategory, strings.Join(tt.allowedSubcategories, ", "))
			}
		})
	}
}

func frontmatterSubcategory(t *testing.T, content []byte) string {
	t.Helper()

	lines := strings.Split(string(content), "\n")
	require.Equal(t, "---", lines[0], "documentation must start with a frontmatter block")

	var subcategory string
	found := false
	for _, line := range lines[1:] {
		if line == "---" {
			require.True(t, found, "frontmatter must contain a subcategory")
			return subcategory
		}
		if strings.HasPrefix(line, "subcategory:") {
			require.False(t, found, "frontmatter must contain only one subcategory")
			subcategory = strings.TrimSpace(strings.TrimPrefix(line, "subcategory:"))
			found = true
		}
	}

	require.FailNow(t, "documentation must end its frontmatter block with ---")
	return ""
}

func getAbsFilePath(file_path string) string {
	absPath, _ := filepath.Abs(file_path)
	return absPath
}
