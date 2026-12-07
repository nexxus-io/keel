package module

// NavigationEntry is a trusted, immutable-at-assembly contribution for the
// workbench. It is presentation metadata, never an authorization decision.
type NavigationEntry struct {
	ID, Title, Icon, Path, Permission string
	Order                             int
	Children                          []NavigationEntry
}

// NavigationContributor is optional. Only explicitly assembled modules are
// queried; the module's Name is used as owner. Implementations return fresh
// data and must not perform I/O or mutate application state.
type NavigationContributor interface{ NavigationEntries() []NavigationEntry }
