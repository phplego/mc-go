package panel

// statMode matches the native mode field when importing SFTP attributes.
type statMode = uint32

// AccessTime returns whole seconds for both the atime column and its sort key.
func (e *Entry) AccessTime() int64 { return e.Stat.Atim.Sec }

// ChangeTime reports metadata changes, distinct from file content changes.
func (e *Entry) ChangeTime() int64 { return e.Stat.Ctim.Sec }
