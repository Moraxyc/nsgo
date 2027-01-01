package driver

import "testing"

func TestIsSoftwareGPU(t *testing.T) {
	for name, want := range map[string]bool{
		"llvmpipe (LLVM 22.1.2, 256 bits)": true,
		"Microsoft Basic Render Driver":    true,
		"GDI Generic":                      true,
		"ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero) (0x0000C0DE)), SwiftShader driver)": true,
		"Android Emulator OpenGL ES Translator (Google SwiftShader)":                                   true,
		"NVIDIA GeForce RTX 5080/PCIe/SSE2":                                                            false,
		"Mesa Intel(R) UHD Graphics 770":                                                               false,
		"Adreno (TM) 740":                                                                              false,
		"":                                                                                             false,
	} {
		if got := IsSoftwareGPU(name); got != want {
			t.Errorf("IsSoftwareGPU(%q) = %v, want %v", name, got, want)
		}
	}
}
