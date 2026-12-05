package winidentity

// Result never exposes a local path or raw Windows filesystem identifiers.
type Result struct {
	Evidence            string `json:"evidence"`
	SameDirectory       bool   `json:"same_directory"`
	SeparateDirectories bool   `json:"separate_directories"`
	MissingRejected     bool   `json:"missing_rejected"`
	RegularFileRejected bool   `json:"regular_file_rejected"`
}
