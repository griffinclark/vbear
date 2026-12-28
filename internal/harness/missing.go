package harness

import (
	"io/fs"
	"os"
	"slices"
)

// A missingProject is a project on the list whose folder moved, was deleted or
// no longer holds a checkout.
type missingProject struct {
	path  string
	empty bool // The folder is still there.
}

func (m missingProject) Error() string {
	if m.empty {
		return "This folder no longer holds a Git project. The project may have been moved or deleted."
	}
	return "vbear can't find the folder of this project. It may have been moved or deleted."
}
func (m missingProject) Is(target error) bool { return target == fs.ErrNotExist }

// A missingFolder is a path that someone gave and that isn't there.
type missingFolder string

func (m missingFolder) Error() string        { return "there is no folder at " + string(m) }
func (m missingFolder) Is(target error) bool { return target == fs.ErrNotExist }

// projectPresent fails with a missingProject when the project at dir is on the
// list and its checkout is gone.
func (l Library) projectPresent(dir string) error {
	c, err := l.Catalog()
	if err != nil {
		return err
	}
	if _, ok := c.FindRepository(dir); !ok {
		return nil
	}
	if present, err := checkoutPresent(dir); present || err != nil {
		return nil // Opening the project reports any other problem.
	}
	_, err = os.Lstat(dir)
	return missingProject{dir, err == nil}
}

// missingRow finds a project whose checkout is gone. One that came back stays
// as it is, because its agents use the harness again.
func (c Catalog) missingRow(dir string) (int, error) {
	i := slices.IndexFunc(c.Repositories, func(row Repository) bool { return row.Path == dir })
	if i < 0 {
		return i, clash("This project isn't on the list anymore. Refresh the page.")
	}
	present, err := checkoutPresent(dir)
	if err == nil && present {
		err = clash("The folder of this project is back. Open the project again.")
	}
	return i, err
}

// RemoveMissing takes a project off the list once its folder is gone.
func (l Library) RemoveMissing(dir string) error {
	return l.writeCatalog(func(c *Catalog) error {
		i, err := c.missingRow(dir)
		if err == nil {
			c.Repositories = slices.Delete(c.Repositories, i, i+1)
		}
		return err
	})
}

// MoveMissing points a project whose folder is gone at the folder it is in now.
func (l Library) MoveMissing(dir, to string) (Repository, error) {
	var row Repository
	err := l.writeCatalog(func(c *Catalog) error {
		i, err := c.missingRow(dir)
		if err != nil {
			return err
		}
		repo, err := openRepo(to)
		if err != nil {
			return err
		}
		row = c.Repositories[i]
		row.Path = repo.root
		if known, ok := c.FindRepository(repo.root); ok {
			repo.lock.Release()
			row = known
			c.Repositories = slices.Delete(c.Repositories, i, i+1)
			return nil
		}
		if row.Mode == PersonalMode {
			if err = repo.resumeSkill(); err == nil {
				_, err = l.resolve(repo, c.Primary)
			}
			repo.lock.Release()
		} else {
			// Verify takes the lock itself.
			repo.lock.Release()
			var release Release
			if release, err = l.Read(row.Digest); err == nil {
				err = Verify(row.Path, release, row.Digest)
			}
		}
		if err == nil {
			c.Repositories[i] = row
		}
		return err
	})
	return row, err
}
