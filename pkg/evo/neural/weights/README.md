# Pretrained Neural Surrogate Checkpoints (`pkg/evo/neural/weights`)

Drop versioned `SurrogateCheckpoint` JSON files exported by the Google Colab `L4` PyTorch trainer here (`*.json`). They are automatically embedded into the Aperture binary via `//go:embed *.json` and loaded with `<1e-5` forward-pass parity by `neural.LoadCheckpoint`.
