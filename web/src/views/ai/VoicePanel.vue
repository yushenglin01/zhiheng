<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Mic, Volume2, Square, AudioLines } from '@lucide/vue'
import {
  active,
  generate,
  getAsset,
  mediaStatus,
  uploadData,
  removeMedia,
  type Provider,
  type Asset,
} from '../../media'
import { key, waiting, type RunDetail } from '../../ai'
import { confirmAction, message } from '../../api'
import { wave, Utterance } from '../../speech'
import worklet from '../../speechCapture.worklet.ts?worker&url'

const props = defineProps<{
  providers: Provider[]
  last?: RunDetail
  busy: boolean
  canAuto: boolean
  submit: (s: string) => Promise<number | undefined>
}>()
const emit = defineEmits<{ active: [boolean] }>()
const draft = defineModel<string>({ required: true })
const readers = computed(() => props.providers.filter((x) => x.kind === 'tts'))
const writers = computed(() => props.providers.filter((x) => x.kind === 'stt'))
const tts = ref(readers.value[0]?.alias),
  stt = ref(writers.value[0]?.alias)
const voices = computed(() => readers.value.find((x) => x.alias === tts.value)?.voices || [])
const voice = ref(voices.value[0]),
  open = ref(false),
  consent = ref(false),
  automatic = ref(false)
const issue = ref(''),
  stage = ref(''),
  listening = ref(false),
  level = ref(0),
  player = ref<HTMLAudioElement>(),
  src = ref('')
const elapsed = ref(0),
  transcript = ref('')
const engaged = computed(() => !!stage.value)
const supported = !!(
  window.isSecureContext &&
  typeof navigator.mediaDevices?.getUserMedia === 'function' &&
  window.AudioContext &&
  window.AudioWorkletNode
)
let once = -1
let session = 0,
  capture: MediaStream | undefined,
  context: AudioContext | undefined,
  node: AudioWorkletNode | undefined
let samples: Float32Array[] = [],
  monitor = new Utterance(),
  timer = 0,
  press = false
let task: Asset | undefined
watch(tts, () => {
  voice.value = voices.value[0]
})
watch([tts, voice, stt], () => {
  consent.value = false
})
watch(engaged, (v) => emit('active', v))
function stopCapture() {
  window.clearTimeout(timer)
  if (node) {
    node.port.onmessage = null
    node.disconnect()
    node = undefined
  }
  capture?.getTracks().forEach((t) => t.stop())
  capture = undefined
  if (context) {
    void context.close().catch(() => {})
    context = undefined
  }
  listening.value = false
  level.value = 0
  elapsed.value = 0
}
function release() {
  player.value?.pause()
  if (src.value) URL.revokeObjectURL(src.value)
  src.value = ''
}
function stop() {
  session++
  press = false
  automatic.value = false
  stopCapture()
  samples = []
  release()
  stage.value = ''
  const old = task
  task = undefined
  if (old && active(old)) void removeMedia(old, false).catch(() => {})
  emit('active', false)
}
function fail(e: unknown, token: number) {
  if (session !== token) return
  stop()
  issue.value = e instanceof Error ? e.message : message(e)
}
function hide() {
  stop()
  open.value = false
  consent.value = false
  issue.value = ''
  transcript.value = ''
}
function visibility() {
  if (document.hidden) hide()
}
function escape(e: KeyboardEvent) {
  if (e.key === 'Escape' && open.value) hide()
}
onMounted(() => {
  document.addEventListener('visibilitychange', visibility)
  window.addEventListener('pagehide', hide)
  window.addEventListener('keydown', escape)
})
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', visibility)
  window.removeEventListener('pagehide', hide)
  window.removeEventListener('keydown', escape)
  hide()
})
function valid(token: number) {
  if (token !== session || (!consent.value && token !== once) || !open.value || document.hidden)
    throw Error(ui('语音会话已停止。'))
}
const delay = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))
async function fileFor(token: number, request: Parameters<typeof generate>[0]) {
  valid(token)
  let item = await generate(request)
  if (token !== session) {
    if (active(item)) void removeMedia(item, false).catch(() => {})
    throw Error(ui('已取消'))
  }
  task = item
  const until = Date.now() + 100000
  while (active(item)) {
    await delay(700)
    valid(token)
    if (Date.now() > until) throw Error(ui('语音处理超时，请查看多媒体记录。'))
    item = await mediaStatus(item.id)
    valid(token)
    task = item
  }
  task = undefined
  if (item.state !== 'succeeded') throw Error(item.detail || ui('语音处理未成功。'))
  const file = await getAsset(item)
  valid(token)
  return file
}
async function speak(text: string, token: number, runId?: number) {
  valid(token)
  if (!text.trim() || !tts.value || !voice.value) throw Error(ui('请选择已授权的音色。'))
  stage.value = '合成语音中'
  const prompt = Array.from(text).slice(0, 4000).join('')
  if (prompt !== text) issue.value = ui('本次只朗读前 4000 字。')
  const file = await fileFor(token, {
    key: key(),
    voice: voice.value,
    provider: tts.value,
    prompt,
    runId,
    consent: true,
  })
  valid(token)
  release()
  src.value = URL.createObjectURL(file)
  stage.value = '正在朗读'
  await nextTick()
  valid(token)
  const audio = player.value
  if (!audio) throw Error(ui('音频播放组件未就绪。'))
  try {
    await audio.play()
  } catch {
    if (token === session) stage.value = '请点击播放继续'
  }
}
async function read(t?: RunDetail) {
  if (engaged.value || !tts.value) return
  const token = ++session
  open.value = true
  issue.value = ''
  if (!consent.value) {
    if (
      !(await confirmAction(ui('将本次朗读正文交给所选内网语音服务，消耗本人创作额度。'), ui('确认朗读'))) ||
      token !== session
    )
      return
    once = token
  }
  try {
    await speak(t?.answer?.text || '你好，这里是知衡。现在为你试听所选音色。', token, t?.run.id)
  } catch (e) {
    fail(e, token)
  }
}
defineExpose({ read })
function ended() {
  release()
  if (automatic.value && props.canAuto && !props.busy) {
    void start(session)
    return
  }
  stop()
}
async function start(token: number) {
  try {
    valid(token)
    if (!supported || !stt.value) throw Error(ui('需要 HTTPS 或回环地址，并允许浏览器使用麦克风。'))
    issue.value = ''
    stage.value = '正在打开麦克风'
    const track = await navigator.mediaDevices.getUserMedia({
      audio: { channelCount: 1, noiseSuppression: true, echoCancellation: true },
      video: false,
    })
    if (token !== session || (!automatic.value && !press)) {
      track.getTracks().forEach((t) => t.stop())
      return
    }
    capture = track
    valid(token)
    const ctx = new AudioContext()
    context = ctx
    await ctx.resume()
    valid(token)
    await ctx.audioWorklet.addModule(worklet)
    valid(token)
    const processor = new AudioWorkletNode(ctx, 'voice-input')
    node = processor
    monitor = new Utterance()
    samples = []
    processor.port.onmessage = ({ data }: { data: Float32Array }) => {
      if (token !== session || !listening.value) return
      const state = monitor.push(data, ctx.sampleRate)
      samples.push(data)
      level.value = Math.min(1, monitor.level * 8)
      elapsed.value = Math.floor(monitor.elapsed)
      if (state === 'quiet' && automatic.value) {
        fail(Error(ui('未检测到持续说话，已停止收音。')), token)
        return
      }
      if (monitor.elapsed >= 45 || (automatic.value && state === 'finish')) void finish(token)
    }
    track.getAudioTracks()[0]?.addEventListener(
      'ended',
      () => {
        if (token === session && listening.value) fail(Error(ui('麦克风已断开')), token)
      },
      { once: true },
    )
    ctx.createMediaStreamSource(track).connect(processor)
    processor.connect(ctx.destination)
    listening.value = true
    stage.value = automatic.value ? '正在听，停顿后发送' : '松开结束录音'
    timer = window.setTimeout(() => {
      if (session === token && listening.value) void finish(token)
    }, 45500)
  } catch (e) {
    fail(e, token)
  }
}
async function finish(token: number) {
  if (!listening.value || !context || token !== session) return
  const rate = context.sampleRate
  stopCapture()
  try {
    stage.value = '内网转写中'
    const raw = wave(samples, rate)
    samples = []
    const file = await fileFor(token, {
      key: key(),
      provider: stt.value,
      prompt: '',
      consent: true,
      file: { name: 'voice.wav', data: await uploadData(new Blob([raw], { type: 'audio/wav' })) },
    })
    const text = (await file.text()).trim()
    valid(token)
    if (!text || Array.from(text).length > 4000) throw Error(ui('转写为空或超出 4000 字，请在多媒体中查看。'))
    if (!automatic.value || !props.canAuto || props.busy || text.startsWith('/')) {
      if (!draft.value.trim()) draft.value = text
      else transcript.value = text
      stop()
      return
    }
    stage.value = '等待员工回答'
    const runId = await props.submit(text)
    valid(token)
    if (!runId) {
      transcript.value = text
      throw Error(ui('未发送，已保留转写。'))
    }
    const until = Date.now() + 150000
    while (Date.now() < until) {
      await delay(300)
      valid(token)
      const result = props.last
      if (!result || result.run.id !== runId) throw Error(ui('当前会话已改变，已退出连续对话。'))
      if (waiting(result.run)) continue
      if (result.run.state !== 'succeeded' || !result.answer?.text)
        throw Error(ui('未取得有效回答，已退出连续对话。'))
      await speak(result.answer.text, token, runId)
      return
    }
    throw Error(ui('等待回答超时，已停止收音。'))
  } catch (e) {
    fail(e, token)
  }
}
function down(e?: PointerEvent) {
  if (engaged.value || !consent.value || props.busy || (e && e.button !== 0)) return
  if (e) (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  press = true
  void start(++session)
}
function up() {
  if (!press) return
  press = false
  if (listening.value) void finish(session)
  else if (stage.value === '正在打开麦克风') stop()
}
async function continuous() {
  if (!props.canAuto || props.busy || !consent.value || engaged.value) return
  const token = ++session
  if (
    !(await confirmAction(
      ui(
        '每次说完后会自动转写、发送给当前员工并朗读回答。会消耗模型和语音额度，直到停止、离开页面或长时间静音。',
      ),
      ui('开始连续对话'),
    )) ||
    token !== session ||
    !props.canAuto
  )
    return
  automatic.value = true
  void start(token)
}
</script>
<template>
  <div class="speech" :class="{ expanded: open }">
    <div class="row wrap tight">
      <button class="flat" @click="open ? hide() : (open = true)">
        <AudioLines />
        {{ open ? ui('收起语音') : ui('语音') }}
      </button>
      <template v-if="open">
        <select v-if="writers.length" :aria-label="ui('转写服务')" v-model="stt" :disabled="engaged">
          <option v-for="t in writers" :key="t.alias" :value="t.alias">{{ t.name }}</option>
        </select>
        <select v-if="readers.length" :aria-label="ui('朗读服务')" v-model="tts" :disabled="engaged">
          <option v-for="t in readers" :key="t.alias" :value="t.alias">{{ t.name }}</option>
        </select>
        <select v-if="voices.length" :aria-label="ui('朗读音色')" v-model="voice" :disabled="engaged">
          <option v-for="v in voices" :key="v">{{ v }}</option>
        </select>
        <button v-if="tts" class="flat" :disabled="engaged" @click="read()">
          <Volume2 />
          {{ ui('试听音色') }}
        </button>
      </template>
    </div>
    <template v-if="open">
      <label class="tick" v-if="!engaged">
        <input type="checkbox" v-model="consent" />
        {{ ui('同意使用所选内网语音服务，转写和朗读计入多媒体额度') }}
      </label>
      <small v-if="stt && !supported">{{ ui('录音需要安全浏览器环境，请使用 HTTPS 或回环地址。') }}</small>
      <div class="row wrap tight">
        <button
          v-if="stt"
          class="hold"
          :class="{ record: listening }"
          :disabled="!supported || !consent || props.busy || (engaged && !press)"
          @pointerdown="down"
          @pointerup="up"
          @pointercancel="stop"
          @lostpointercapture="up"
          @keydown.space.prevent="!$event.repeat && down()"
          @keyup.space.prevent="up"
          @blur="up"
        >
          <Mic />
          {{ ui('按住说话') }}
        </button>
        <button
          v-if="stt && tts && !engaged"
          :disabled="!consent || !supported || !canAuto || props.busy"
          @click="continuous"
        >
          {{ ui('连续对话') }}
        </button>
        <span role="status" v-if="engaged">
          {{ stage }}
          <template v-if="listening">{{ ui('· {0} 秒', elapsed) }}</template>
        </span>
        <meter v-if="listening" min="0" max="1" :value="level" :aria-label="ui('输入音量')" />
        <button v-if="engaged" @click="stop">
          <Square />
          {{ ui('停止语音') }}
        </button>
        <audio
          v-if="src"
          ref="player"
          controls
          :src="src"
          @ended="ended"
          @error="fail(Error('当前浏览器无法播放该音频'), session)"
        ></audio>
      </div>
      <p v-if="issue" role="alert" class="alert">{{ issue }}</p>
      <p v-if="transcript" class="transcript">{{ transcript }}</p>
    </template>
  </div>
</template>
<style scoped>
.expanded {
  display: grid;
  gap: 8px;
  flex: 1 1 100%;
  min-width: 0;
  background: var(--faint);
  padding: 10px 12px;
  border: 1px solid var(--line);
  border-radius: 14px;
}
.speech select {
  width: auto;
  max-width: 100%;
  font-size: 13px;
}
.speech .hold {
  touch-action: none;
  user-select: none;
}
.speech .record {
  color: var(--red);
}
.speech audio {
  height: 36px;
  width: min(100%, 300px);
}
.speech meter {
  width: 60px;
}
.speech [role='status'] {
  font-size: 13px;
  color: var(--muted);
}
.transcript {
  max-height: 100px;
  overflow: auto;
  overflow-wrap: anywhere;
}
</style>
