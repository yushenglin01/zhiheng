// Bundled as a same-origin script. No network or speech vendor SDK.
export {}
declare class AudioWorkletProcessor {
  readonly port: MessagePort
}
declare function registerProcessor(name: string, ctor: typeof AudioWorkletProcessor): void
class VoiceInput extends AudioWorkletProcessor {
  private buffer = new Float32Array(1024)
  private cursor = 0
  process(inputs: Float32Array[][]) {
    const channel = inputs[0]?.[0]
    if (channel)
      for (const v of channel) {
        this.buffer[this.cursor++] = v
        if (this.cursor === this.buffer.length) {
          this.port.postMessage(this.buffer, [this.buffer.buffer])
          this.cursor = 0
          this.buffer = new Float32Array(1024)
        }
      }
    return true
  }
}
registerProcessor('voice-input', VoiceInput)
