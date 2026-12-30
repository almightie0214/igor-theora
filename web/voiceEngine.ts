export interface VoiceEngine {
  supported: boolean; has_cuda: boolean; gpu_name: string; vram_mb: number
  effective_language: string; recommended_model: string
  models: {id: string; size_mb: number; english_only: boolean; downloaded: boolean}[]
  installed: boolean; accelerator: string; model: string; disk_bytes: number; language_mismatch: boolean
  running: boolean; starting: boolean; port: number; last_error: string
  installing: boolean; stage: string; downloaded_bytes: number; total_bytes: number; error: string
  mode: 'managed' | 'custom' | 'none'
}
