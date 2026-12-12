package core

// Only local, reviewed module versions are selectable. Existing signed
// manifests omit this field and preserve default bundled behavior.
func validSourceModuleSelection(source, selection string) bool {
	if selection == "" { return true }
	switch source {
	case sourceHongguo:
		return selection == "native" || selection == "bundled-v1" || selection == "bundled-v2"
	case sourceHanxiaoquan, sourceIkanBot, sourceChaoliu:
		return selection == "native" || selection == "bundled-v1"
	default:
		return false
	}
}

func (d *Downloader) bundledSourceModuleEnabled(source string) bool {
	switch source {
	case sourceHongguo:
		return d.compatibilityEntry(source).SourceModule != "native"
	case sourceHanxiaoquan, sourceIkanBot, sourceChaoliu:
		selection := d.compatibilityEntry(source).SourceModule
		return selection == "" || selection == "bundled-v1"
	default:
		return false
	}
}
