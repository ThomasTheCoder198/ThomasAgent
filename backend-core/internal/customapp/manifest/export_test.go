package manifest

// SchemaJSON is the embedded manifest schema, for the drift test against contracts/.
func SchemaJSON() []byte { return schemaJSON }

// LoaderCallsForTest reports how many times the compiler asked the deny loader for a document.
func LoaderCallsForTest() int { return int(loaderCalls.Load()) }
