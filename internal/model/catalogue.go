// Package model owns the local AI: which weights to run, fetching them safely,
// and supervising the inference runtime.
//
// The user is never asked about GGUF, quantisation, context length or GPU
// offload. They see "Balanced AI selected"; everything here is what makes that
// sentence true.
package model

import (
	"fmt"

	"github.com/alexm/vela/internal/hardware"
)

const gib = 1 << 30

// Model is one downloadable set of weights.
//
// Sizes and hashes are pinned rather than discovered at runtime: a download
// that cannot be checked against a known digest is not a verified download,
// and the specification requires verification before anything is installed.
type Model struct {
	ID string
	// Name is what the user sees. It describes the role, not the architecture.
	Name string
	Tier hardware.Tier

	Repo   string
	File   string
	SHA256 string
	Bytes  int64

	// Params and Quant are shown only under "Show details".
	Params string
	Quant  string

	// Context is the token window the runtime is started with.
	//
	// Kept deliberately small. The KV cache lives in the same video memory the
	// layers need, so a generous context buys nothing and costs the offload:
	// measured on an 8 GB card, a 16k window left so little room that generation
	// ran at 7.9 tokens per second. Understanding a request needs a few hundred
	// tokens; the tasks that need more will chunk their input instead.
	Context int
	// Layers is the transformer block count, needed to work out how much of
	// the model actually fits on a given graphics card.
	Layers int
}

// URL is the download address for the weights.
func (m Model) URL() string {
	return fmt.Sprintf("https://huggingface.co/%s/resolve/main/%s?download=true", m.Repo, m.File)
}

// SourceLabel is the human answer to "where is this coming from?", which the
// confirmation dialog has to be able to state plainly.
func (m Model) SourceLabel() string { return "Hugging Face · " + m.Repo }

// MemoryNeed estimates the resident memory the model will occupy.
//
// The weights are only part of it: the KV cache grows with the context window
// and is what actually pushes a marginal machine into swap. Underestimating
// here produces exactly the failure-to-load the fallback path exists to catch,
// so the estimate is deliberately generous.
func (m Model) MemoryNeed() uint64 {
	weights := uint64(m.Bytes)
	// Runtime overhead: compute buffers, the tokeniser, allocator slack.
	overhead := weights / 10
	// KV cache, roughly 0.5 MB per thousand tokens per billion parameters at
	// this quantisation. Approximated from the context window alone, which is
	// the term the user's setting actually controls.
	kv := uint64(m.Context) * 140 * 1024 / 1000
	return weights + overhead + kv
}

// Catalogue is every model Vela knows how to run, smallest first.
//
// Every hash and byte count below was read from the Hugging Face repository
// listing, not estimated.
var Catalogue = []Model{
	{
		ID:      "qwen3-1.7b-q4km",
		Name:    "Minimal Local",
		Tier:    hardware.TierLightweight,
		Repo:    "bartowski/Qwen_Qwen3-1.7B-GGUF",
		File:    "Qwen_Qwen3-1.7B-Q4_K_M.gguf",
		SHA256:  "72c5c3cb38fa32d5256e2fe30d03e7a64c6c79e668ad84057e3bd66e250b24fb",
		Bytes:   1282439584,
		Params:  "1.7B",
		Quant:   "Q4_K_M",
		Context: 4096,
		Layers:  28,
	},
	{
		ID:      "qwen3-4b-q4km",
		Name:    "Lightweight Local",
		Tier:    hardware.TierLightweight,
		Repo:    "Qwen/Qwen3-4B-GGUF",
		File:    "Qwen3-4B-Q4_K_M.gguf",
		SHA256:  "7485fe6f11af29433bc51cab58009521f205840f5b4ae3a32fa7f92e8534fdf5",
		Bytes:   2497280256,
		Params:  "4B",
		Quant:   "Q4_K_M",
		Context: 4096,
		Layers:  36,
	},
	{
		ID:      "qwen3-8b-q4km",
		Name:    "Balanced Local",
		Tier:    hardware.TierBalanced,
		Repo:    "Qwen/Qwen3-8B-GGUF",
		File:    "Qwen3-8B-Q4_K_M.gguf",
		SHA256:  "d98cdcbd03e17ce47681435b5150e34c1417f50b5c0019dd560e4882c5745785",
		Bytes:   5027783488,
		Params:  "8B",
		Quant:   "Q4_K_M",
		Context: 4096,
		Layers:  36,
	},
	{
		ID:      "qwen3-14b-q4km",
		Name:    "Advanced Local",
		Tier:    hardware.TierAdvanced,
		Repo:    "bartowski/Qwen_Qwen3-14B-GGUF",
		File:    "Qwen_Qwen3-14B-Q4_K_M.gguf",
		SHA256:  "915913e22399475dbe6c968ac014d9f1fbe08975e489279aede9d5c7b2c98eb6",
		Bytes:   9001753632,
		Params:  "14B",
		Quant:   "Q4_K_M",
		Context: 4096,
		Layers:  40,
	},
	{
		ID:      "qwen3-32b-q4km",
		Name:    "High-performance Local",
		Tier:    hardware.TierHigh,
		Repo:    "bartowski/Qwen_Qwen3-32B-GGUF",
		File:    "Qwen_Qwen3-32B-Q4_K_M.gguf",
		SHA256:  "e41ec56ddd376963a116da97506fadfccb50fb402bb6f3cb4be0bc179a582bd6",
		Bytes:   19762149696,
		Params:  "32B",
		Quant:   "Q4_K_M",
		Context: 4096,
		Layers:  64,
	},
}

// ByID finds a catalogue entry.
func ByID(id string) (Model, bool) {
	for _, m := range Catalogue {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// Smallest is the last-resort model, used when a larger one fails to load.
func Smallest() Model { return Catalogue[0] }

// Runtime is a pinned llama.cpp build.
type Runtime struct {
	ID      string
	Build   string
	Variant string
	URL     string
	SHA256  string
	Bytes   int64
	// GPU marks a build that can offload layers to the graphics card.
	GPU bool
}

// Runtimes are the inference builds Vela will install.
//
// Two variants rather than one per vendor: the Vulkan build accelerates NVIDIA,
// AMD and Intel alike, which avoids shipping a separate multi-hundred-megabyte
// CUDA toolchain for one vendor. The CPU build is the universal fallback.
var Runtimes = []Runtime{
	{
		ID:      "llama-cpu-x64",
		Build:   "b10447",
		Variant: "cpu",
		URL:     "https://github.com/ggml-org/llama.cpp/releases/download/b10447/llama-b10447-bin-win-cpu-x64.zip",
		SHA256:  "abb88508dbdf56a0a4b330c9733d8b224dbb69f4716117dc1d43456fe69d7d89",
		Bytes:   18448900,
	},
	{
		ID:      "llama-vulkan-x64",
		Build:   "b10447",
		Variant: "vulkan",
		URL:     "https://github.com/ggml-org/llama.cpp/releases/download/b10447/llama-b10447-bin-win-vulkan-x64.zip",
		SHA256:  "ff1a8e264063944ae37cfa0940cadd4dd4f0b816f5d84cb41dfb61306e254ca1",
		Bytes:   34790152,
		GPU:     true,
	},
}

// RuntimeFor picks the inference build for a machine.
func RuntimeFor(cap hardware.Capability) Runtime {
	if cap.GPUAcceleration {
		for _, r := range Runtimes {
			if r.GPU {
				return r
			}
		}
	}
	return Runtimes[0]
}

// GPULayers returns how many transformer blocks will actually fit in the
// available video memory.
//
// Asking llama.cpp for "all layers" when the weights are larger than the card
// is how a confident plan becomes a failed load: an 8 GB card cannot hold an
// 8.4 GB model no matter how firmly it is asked to. Offloading only what fits
// and running the rest on the processor is slower but it works, and the
// interface can then say what is really happening instead of promising full
// acceleration.
func (m Model) GPULayers(usableVRAM uint64) int {
	if usableVRAM == 0 || m.Layers <= 0 || m.Bytes <= 0 {
		return 0
	}
	// The KV cache and compute buffers live on the card too when layers are
	// offloaded, so they come out of the budget before any layer does.
	kv := uint64(m.Context) * 140 * 1024 / 1000
	if usableVRAM <= kv {
		return 0
	}
	budget := usableVRAM - kv

	perLayer := uint64(m.Bytes) / uint64(m.Layers)
	if perLayer == 0 {
		return 0
	}
	fit := int(budget / perLayer)
	if fit >= m.Layers {
		return m.Layers
	}
	if fit < 0 {
		return 0
	}
	return fit
}

// FullyOffloaded reports whether every layer fits on the card.
func (m Model) FullyOffloaded(usableVRAM uint64) bool {
	return m.Layers > 0 && m.GPULayers(usableVRAM) >= m.Layers
}
