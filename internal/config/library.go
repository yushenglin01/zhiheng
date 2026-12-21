package config

import (
	"errors"
	"zhiheng/internal/core"
)

type LibraryFolder struct {
	Name       string `json:"name"`
	Department string `json:"department"`
	Level      string `json:"level"`
	SpaceID    int64  `json:"spaceId,omitempty"`
}

func (s Services) validateFolders() error {
	if len(s.LibraryFolders) > 32 {
		return errors.New("too many knowledge folders")
	}
	for alias, c := range s.LibraryFolders {
		if !providerAlias.MatchString(alias) || !core.Text(c.Name, 60) || !core.Text(c.Department, 48) || !core.Level(c.Level) || c.SpaceID < 0 || c.SpaceID > 8 {
			return errors.New("invalid knowledge folder")
		}
	}
	return nil
}
