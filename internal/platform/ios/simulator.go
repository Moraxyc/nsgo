package ios

// isSimulatorEnv reports whether the process environment belongs to Xcode's iOS or tvOS simulator (CoreSimulator sets SIMULATOR_MODEL_IDENTIFIER and SIMULATOR_UDID).
func isSimulatorEnv(getenv func(string) string) bool {
	if getenv == nil {
		return false
	}
	return getenv("SIMULATOR_MODEL_IDENTIFIER") != "" || getenv("SIMULATOR_UDID") != ""
}
