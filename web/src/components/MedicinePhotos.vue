<template>
  <div class="section">
    <div class="section-head">
      <h2>药品照片</h2>
      <span class="tiny muted">{{ countText }}</span>
    </div>
    <div class="card photos-card">
      <!-- 封面只决定「药品列表缩略图用哪张」；挂在这个药下面的多张用途照片是另一回事 -->
      <div class="cover-row">
        <div class="cover-box" @click="coverImage ? preview(coverImage) : pick()">
          <img v-if="coverThumb" :src="coverThumb" alt="药品封面" />
          <div v-else class="cover-empty"><AppIcon name="camera" :size="22" /><span class="tiny">封面</span></div>
        </div>
        <div class="cover-text">
          <b>封面图片</b>
          <p class="tiny muted">封面只决定药品列表的缩略图用哪张；药盒、盒内包装、说明书等都可以分别存进来，点图片可查看、改用途。</p>
          <div class="cover-btns">
            <button v-if="canUpload" type="button" class="btn btn-primary btn-sm" :disabled="uploading" @click="pick">
              <AppIcon name="camera" :size="16" />{{ addText }}
            </button>
            <button v-if="canEdit && coverImageId" type="button" class="btn btn-ghost btn-sm" :disabled="uploading" @click="setCover(0)">清除封面</button>
          </div>
          <p class="tiny muted tech-note">选完先不上传，逐张写好用途（药盒正面 / 盒内包装 / 说明书…）再一起传；上传前自动压缩（长边 2560px、质量 0.9），服务端另存 420px 缩略图。</p>
        </div>
      </div>

      <!-- 待上传队列：一批里每张用途可以不同；服务端一次请求只带一组 tags，所以按用途分批发 -->
      <div v-if="pending.length" class="pending">
        <div class="pending-head">
          <b class="tiny">{{ pendingHeadText }}</b>
          <div class="pending-tools">
            <SheetSelect v-model="batchPurpose" :options="purposeOptions" placeholder="统一用途" searchable allow-custom custom-label="自己填一个用途" custom-placeholder="例如：拆开的铝箔板" />
            <button type="button" class="btn btn-ghost btn-xs" @click="applyToAll">应用到全部</button>
            <button type="button" class="btn btn-ghost btn-xs" @click="clearPending">清空</button>
          </div>
        </div>
        <div v-for="(p, i) in pending" :key="p.key" class="pending-row">
          <img class="pending-thumb" :src="p.thumb" :alt="pendingAlt(i)" />
          <div class="pending-main">
            <div class="tiny muted pending-name">{{ p.name }} · {{ formatImageSize(p.size) }}</div>
            <SheetSelect v-model="p.purpose" :options="purposeOptions" placeholder="这张是拍什么的" searchable allow-custom custom-label="自己填一个用途" custom-placeholder="例如：拆开的铝箔板" />
          </div>
          <button type="button" class="icon-btn" :aria-label="removeAlt(i)" @click="dropPending(i)"><AppIcon name="close" :size="16" /></button>
        </div>
        <div v-if="uploading" class="upload-progress">
          <div class="upload-bar"><span :style="barStyle" /></div>
          <div class="tiny muted">{{ uploadProgressText }}</div>
        </div>
        <button type="button" class="btn btn-primary btn-block" style="margin-top:8px" :disabled="uploading || !pending.length" @click="uploadPending">{{ submitText }}</button>
      </div>

      <div v-if="loading" class="tiny muted" style="margin-top:10px">照片加载中…</div>
      <div v-else-if="images.length" class="photo-grid">
        <div v-for="img in images" :key="img.id" class="photo-tile" :class="tileClass(img)">
          <img v-if="thumbs[img.id]" :src="thumbs[img.id]" :alt="img.title" loading="lazy" @click="preview(img)" />
          <div v-else class="tile-loading" @click="preview(img)">加载中…</div>
          <span class="badge purpose-badge">{{ purposeOf(img) }}</span>
          <span v-if="img.id === coverImageId" class="badge done cover-badge">封面</span>
          <div class="tile-actions">
            <button v-if="canEdit && img.id !== coverImageId" class="tile-btn" @click.stop="setCover(img.id)">设为封面</button>
            <button v-if="canDelete" class="tile-btn danger" :aria-label="deleteAlt(img)" @click.stop="remove(img)"><AppIcon name="trash" :size="14" /></button>
          </div>
        </div>
      </div>
      <p v-else-if="!pending.length" class="tiny muted" style="margin-top:10px">还没有照片。可以分别拍药盒正面、盒内包装（铝塑板 / 瓶装）、说明书、药片外观，标上用途后家人核对不容易拿错。</p>

      <input ref="fileInput" type="file" accept="image/*" multiple class="hidden-input" @change="onPick" />
    </div>

    <Teleport to="body">
      <div v-if="previewImg" class="sheet-backdrop" @click.self="closePreview">
        <section class="sheet photo-sheet" role="dialog" :aria-label="previewImg.title">
          <div class="sheet-grab" />
          <div class="sheet-head"><div><div class="eyebrow">{{ purposeOf(previewImg) }}</div><h2>{{ previewImg.title }}</h2></div><button class="icon-btn" aria-label="关闭" @click="closePreview"><AppIcon name="close" /></button></div>
          <div class="sheet-body">
            <div class="photo-body"><img v-if="previewUrl" :src="previewUrl" :alt="previewImg.title" /><div v-else class="tiny muted">图片加载中…</div></div>
            <div class="field" style="margin-top:12px">
              <label>用途</label>
              <div class="purpose-row">
                <button v-for="o in purposeOptions" :key="String(o.value)" type="button" class="purpose-chip" :class="chipClass(o)" :disabled="!canImageEdit || savingTag" @click="setPurpose(previewImg, String(o.value))">{{ o.label }}</button>
                <SheetSelect v-if="canImageEdit" v-model="customPurpose" :options="purposeOptions" placeholder="自己填…" searchable allow-custom custom-label="填一个用途" custom-placeholder="例如：拆开的铝箔板" @update:model-value="useCustomPurpose" />
              </div>
              <p v-if="!canImageEdit" class="tiny muted" style="margin-top:4px">当前身份只能查看，改用途需要图片的编辑权限。</p>
            </div>
            <div class="field">
              <label>备注</label>
              <textarea v-model="previewNote" class="textarea" rows="2" :disabled="!canImageEdit" placeholder="例如：这板有效期到 2027-03，放药箱第二层"></textarea>
              <button v-if="canImageEdit" type="button" class="btn btn-outline btn-sm" style="margin-top:6px" :disabled="savingNote || noteUnchanged" @click="saveNote">{{ noteSaveText }}</button>
            </div>
          </div>
          <div class="sheet-foot">
            <button v-if="canEdit && previewImg.id !== coverImageId" type="button" class="btn btn-outline" @click="setCover(previewImg.id)">设为封面</button>
            <button v-if="canEdit && previewImg.id === coverImageId" type="button" class="btn btn-outline" @click="setCover(0)">取消封面</button>
            <button v-if="canDelete" type="button" class="btn btn-danger" @click="remove(previewImg)">删除</button>
            <button type="button" class="btn btn-ghost" @click="closePreview">关闭</button>
          </div>
        </section>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import AppIcon from './AppIcon.vue'
import SheetSelect from './SheetSelect.vue'
import { imageApi, medicineApi, type BookImage } from '../api/medcare'
import { compressImageFile, dropThumb, formatImageSize, loadThumb } from '../utils/image'
import { useBookStore } from '../stores/book'
import { useUIStore } from '../stores/ui'

const props = defineProps<{ bookId: number; medicineId: number; medicineName?: string; coverImageId: number }>()
const emit = defineEmits<{ (e: 'update:cover', id: number): void }>()

const book = useBookStore()
const ui = useUIStore()
const canUpload = computed(() => book.canImageUpload)
const canEdit = computed(() => book.canMedicineEdit)
const canDelete = computed(() => book.canImageDelete)
// 改用途/备注走图片编辑接口，权限格是 image:edit，与「设为封面」（药品编辑）不是同一格。
const canImageEdit = computed(() => book.canImageEdit)

// 拍摄用途直接写进图片 tags[0]：图片管理页的搜索（q 命中 tags）与本页徽标共用这一个口径。
const PURPOSES = ['药盒正面', '盒内包装', '说明书', '药片实拍', '开封倒出', '有效期标签', '处方医嘱', '其他']
const purposeOptions = PURPOSES.map((v) => ({ value: v, label: v }))
const MAX_PENDING = 9

const images = ref<BookImage[]>([])
const thumbs = reactive<Record<number, string>>({})
const loading = ref(false)
const uploading = ref(false)
const progress = ref(0)
const uploadGroupIndex = ref(0)
const uploadGroupTotal = ref(1)
const fileInput = ref<HTMLInputElement | null>(null)
const coverImage = computed(() => images.value.find((i) => i.id === props.coverImageId) || null)
const coverThumb = computed(() => (props.coverImageId ? thumbs[props.coverImageId] || '' : ''))

// 待上传队列：先压缩、先标用途，点「上传」才落库，避免一次选错就得整批重来。
type Pending = { key: number; file: File; name: string; size: number; originalSize: number; thumb: string; purpose: string }
const pending = ref<Pending[]>([])
const batchPurpose = ref(PURPOSES[0])
let pendingKey = 0

function purposeOf(img: BookImage) { return (img.tags && img.tags[0]) || '未标注' }
// 汇总成「盒内包装 2 · 药盒正面 1」，一眼看出这个药存了哪几类照片
const purposeSummary = computed(() => {
  const map = new Map<string, number>()
  for (const img of images.value) { const k = purposeOf(img); map.set(k, (map.get(k) || 0) + 1) }
  return [...map.entries()].sort((a, b) => b[1] - a[1]).slice(0, 3).map(([k, n]) => k + ' ' + n).join(' · ')
})
const countText = computed(() => images.value.length + ' 张' + (purposeSummary.value ? ' · ' + purposeSummary.value : ''))
// 模板里不写带引号的字符串拼接：表达式收到下面这几个函数，手机端也方便复用
function pendingAlt(i: number) { return '待上传第' + (i + 1) + '张' }
function removeAlt(i: number) { return '移除第' + (i + 1) + '张' }
function deleteAlt(img: BookImage) { return '删除' + img.title }
function tileClass(img: BookImage) { return { 'is-cover': img.id === props.coverImageId } }
const addText = computed(() => (uploading.value ? '上传中 ' + progress.value + '%' : '添加照片'))
const pendingHeadText = computed(() => '待上传 ' + pending.value.length + ' 张')
const submitText = computed(() => (uploading.value ? '上传中…' : '上传 ' + pending.value.length + ' 张'))
const uploadProgressText = computed(() => '正在上传第 ' + (uploadGroupIndex.value + 1) + '/' + uploadGroupTotal.value + ' 批 · ' + progress.value + '%')
const barStyle = computed(() => ({ width: progress.value + '%' }))
async function load() {
  if (!props.bookId || !props.medicineId || !book.canImageView) return
  loading.value = true
  try {
    const res = await imageApi.list(props.bookId, { medicine_id: props.medicineId, pageSize: 100 })
    images.value = (res.data?.data?.items || []) as BookImage[]
    await Promise.all(images.value.map(async (img) => {
      try { thumbs[img.id] = await loadThumb(props.bookId, img.id) } catch { /* 单张失败不影响其它 */ }
    }))
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '读取药品图片失败', 'error')
  } finally { loading.value = false }
}

function pick() { if (!uploading.value) fileInput.value?.click() }

// 选文件只做压缩与入队，不直接上传：这样能逐张标用途，也不会选错就得回图片管理页删
async function onPick(e: Event) {
  const input = e.target as HTMLInputElement
  const picked = Array.from(input.files || [])
  input.value = ''
  if (!picked.length || !props.bookId || !props.medicineId) return
  const max = 20 * 1024 * 1024
  if (picked.some((f) => f.size > max)) { ui.showToast('单张图片不能超过 20MB', 'error'); return }
  const room = MAX_PENDING - pending.value.length
  if (room <= 0) { ui.showToast('一次最多先准备 ' + MAX_PENDING + ' 张，先上传或清空再继续', 'info'); return }
  const take = picked.slice(0, room)
  const items: Pending[] = []
  for (const f of take) {
    const c = await compressImageFile(f)
    items.push({ key: ++pendingKey, file: c, name: f.name || 'photo.jpg', size: c.size, originalSize: f.size, thumb: URL.createObjectURL(c), purpose: batchPurpose.value || PURPOSES[0] })
  }
  pending.value = pending.value.concat(items)
  if (picked.length > take.length) ui.showToast('一次最多 ' + MAX_PENDING + ' 张，已先放入 ' + take.length + ' 张', 'info')
}

function applyToAll() {
  const p = String(batchPurpose.value || '').trim()
  if (!p) { ui.showToast('先选一个用途', 'info'); return }
  for (const it of pending.value) it.purpose = p
  ui.showToast('已全部标为「' + p + '」')
}

function revokePending(it: Pending) { try { URL.revokeObjectURL(it.thumb) } catch { /* 已回收 */ } }
function dropPending(i: number) { const it = pending.value[i]; if (it) revokePending(it); pending.value.splice(i, 1) }
function clearPending() { for (const it of pending.value) revokePending(it); pending.value = [] }

// 一次请求只能带一组 tags/title，所以按用途分组，一组一发；进度按组数摊平
async function uploadPending() {
  if (!props.bookId || !props.medicineId || !pending.value.length || uploading.value) return
  const groups = new Map<string, Pending[]>()
  for (const it of pending.value) {
    const k = String(it.purpose || '').trim() || '其他'
    if (!groups.has(k)) groups.set(k, [])
    groups.get(k)!.push(it)
  }
  const list = [...groups.entries()]
  uploading.value = true
  progress.value = 0
  uploadGroupTotal.value = list.length
  uploadGroupIndex.value = 0
  let firstAdded: BookImage | null = null
  let count = 0
  let saved = 0
  try {
    for (let i = 0; i < list.length; i++) {
      const purpose = list[i][0]
      const items = list[i][1]
      uploadGroupIndex.value = i
      const fd = new FormData()
      for (const it of items) fd.append('files', it.file, it.name)
      fd.append('medicine_id', String(props.medicineId))
      fd.append('category', 'medicine')
      // 用 JSON 数组传 tags：服务端 parseImageTags 会按逗号/空格切词，自定义用途里带空格才不会被切碎
      fd.append('tags', JSON.stringify([purpose]))
      // 标题带上用途，图片管理页与搜索看到的才是「芬吗通 · 盒内包装」而不是 IMG_1234
      fd.append('title', ((props.medicineName || '药品照片') + ' · ' + purpose).slice(0, 90))
      const res = await imageApi.upload(props.bookId, fd, (ev: any) => {
        if (ev && ev.total) progress.value = Math.min(99, Math.round(((i + ev.loaded / ev.total) / list.length) * 100))
      })
      const added = (res.data?.data?.items || []) as BookImage[]
      count += added.length || items.length
      saved += items.reduce((s, it) => s + Math.max(0, it.originalSize - it.size), 0)
      if (!firstAdded && added.length) firstAdded = added[0]
    }
    progress.value = 100
    clearPending()
    ui.showToast('已上传 ' + count + ' 张照片' + (saved > 0 ? '，压缩节省 ' + formatImageSize(saved) : ''))
    await load()
    // 第一张自动当封面，省一步操作（已有封面时不动）
    if (!props.coverImageId && firstAdded) await setCover(firstAdded.id, true)
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '上传失败', 'error')
  } finally {
    uploading.value = false
    progress.value = 0
  }
}

async function setCover(id: number, silent = false) {
  if (!props.bookId || !props.medicineId) return
  try {
    await medicineApi.setCover(props.bookId, props.medicineId, id)
    emit('update:cover', id)
    if (!silent) ui.showToast(id ? '已设为封面' : '已清除封面')
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '设置封面失败', 'error')
  }
}

async function remove(img: BookImage) {
  const ok = await ui.confirm({ title: '删除这张图片？', message: '「' + img.title + '」将从药品照片里移除，删除后无法恢复。', confirmText: '删除' })
  if (!ok) return
  try {
    await imageApi.remove(props.bookId, img.id)
    dropThumb(props.bookId, img.id)
    delete thumbs[img.id]
    if (img.id === props.coverImageId) emit('update:cover', 0)
    ui.showToast('已删除图片')
    if (previewImg.value && previewImg.value.id === img.id) closePreview()
    await load()
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '删除失败', 'error')
  }
}

// 预览弹层同时是「这张照片的说明页」：改用途、写备注都在这里，不用跳去图片管理
const previewImg = ref<BookImage | null>(null)
const previewUrl = ref('')
const previewNote = ref('')
const customPurpose = ref('')
const savingTag = ref(false)
const savingNote = ref(false)
const noteUnchanged = computed(() => !previewImg.value || previewNote.value === (previewImg.value.note || ''))
const noteSaveText = computed(() => (savingNote.value ? '保存中…' : '保存备注'))
function chipClass(o: { value: string | number }) { return { active: !!previewImg.value && purposeOf(previewImg.value) === String(o.value) } }
let previewObjectUrl = ''
async function preview(img: BookImage) {
  previewImg.value = img
  previewNote.value = img.note || ''
  customPurpose.value = ''
  if (previewObjectUrl) { try { URL.revokeObjectURL(previewObjectUrl) } catch { /* 已回收 */ } ; previewObjectUrl = '' }
  previewUrl.value = ''
  try {
    const res = await imageApi.file(props.bookId, img.id)
    previewObjectUrl = URL.createObjectURL(res.data as Blob)
    previewUrl.value = previewObjectUrl
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '读取图片失败', 'error')
  }
}
function closePreview() {
  previewImg.value = null
  previewUrl.value = ''
  if (previewObjectUrl) { try { URL.revokeObjectURL(previewObjectUrl) } catch { /* 已回收 */ } ; previewObjectUrl = '' }
}

// 用途只占 tags[0]，后面的标签（用户自己加的）原样保留；标题里带着旧用途的一并换掉，两处口径一致
async function setPurpose(img: BookImage, purpose: string) {
  const next = String(purpose || '').trim().slice(0, 20)
  if (!next || !canImageEdit.value || savingTag.value) return
  const old = (img.tags && img.tags[0]) || ''
  if (old === next) return
  const tags = [...(img.tags || [])]
  if (tags.length) tags[0] = next
  else tags.push(next)
  let title = old && img.title.includes(old) ? img.title.split(old).join(next) : img.title
  title = String(title || '').trim().slice(0, 100) || next
  savingTag.value = true
  try {
    await imageApi.update(props.bookId, img.id, { title, category: img.category, tags, note: img.note || '' })
    img.tags = tags
    img.title = title
    ui.showToast('已标为「' + next + '」')
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '改用途失败', 'error')
  } finally { savingTag.value = false }
}
function useCustomPurpose(v: unknown) {
  const p = String(v ?? '').trim()
  customPurpose.value = ''
  if (p && previewImg.value) void setPurpose(previewImg.value, p)
}
async function saveNote() {
  const img = previewImg.value
  if (!img || !canImageEdit.value || savingNote.value) return
  savingNote.value = true
  try {
    await imageApi.update(props.bookId, img.id, { title: img.title, category: img.category, tags: img.tags || [], note: previewNote.value })
    img.note = previewNote.value
    ui.showToast('已保存备注')
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '保存备注失败', 'error')
  } finally { savingNote.value = false }
}

onMounted(load)
// 换药或换本时丢掉未上传的队列，否则标着这个药用途的照片会传到另一个药下面
watch(() => [props.bookId, props.medicineId], () => { clearPending(); closePreview(); load() })
onUnmounted(() => { clearPending(); if (previewObjectUrl) { try { URL.revokeObjectURL(previewObjectUrl) } catch { /* 已回收 */ } } })
</script>

<style scoped>
.photos-card { padding: 12px; }
/* 手机端优先给信息与操作留地方，压缩参数这类技术性说明只在桌面显示 */
@media (max-width: 899.98px) { .tech-note { display: none; } }
.cover-row { display: flex; gap: 12px; align-items: flex-start; }
.cover-box { flex: 0 0 auto; width: 84px; height: 84px; border-radius: 12px; overflow: hidden; border: 1px solid var(--mc-border); background: var(--mc-surface-2); display: grid; place-items: center; cursor: pointer; }
.cover-box img { width: 100%; height: 100%; object-fit: cover; display: block; }
.cover-empty { display: grid; place-items: center; gap: 2px; color: var(--mc-text-muted); }
.cover-text { min-width: 0; flex: 1 1 auto; display: flex; flex-direction: column; gap: 5px; }
.cover-text b { font-size: 14px; }
.cover-btns { display: flex; gap: 8px; flex-wrap: wrap; }
.pending { margin-top: 12px; padding: 10px; border: 1px dashed var(--mc-border); border-radius: 12px; background: var(--mc-surface-2); }
.pending-head { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; justify-content: space-between; }
.pending-head b { color: var(--mc-text-muted); }
.pending-tools { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.pending-row { display: flex; gap: 8px; align-items: center; margin-top: 8px; padding: 6px; background: var(--mc-surface); border: 1px solid var(--mc-border); border-radius: 10px; }
.pending-thumb { flex: 0 0 auto; width: 44px; height: 44px; border-radius: 8px; object-fit: cover; display: block; }
.pending-main { flex: 1 1 auto; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.pending-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.upload-progress { margin-top: 10px; }
.upload-bar { height: 6px; border-radius: 999px; background: var(--mc-surface-2); overflow: hidden; }
.upload-bar span { display: block; height: 100%; background: var(--mc-primary); transition: width .2s; }
.photo-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin-top: 12px; }
.photo-tile { position: relative; border-radius: 12px; overflow: hidden; border: 1px solid var(--mc-border); background: var(--mc-surface-2); aspect-ratio: 1 / 1; }
.photo-tile.is-cover { border-color: var(--mc-primary); box-shadow: 0 0 0 1px var(--mc-primary); }
.photo-tile img { width: 100%; height: 100%; object-fit: cover; display: block; cursor: zoom-in; }
.tile-loading { width: 100%; height: 100%; display: grid; place-items: center; font-size: 11px; color: var(--mc-text-muted); }
.cover-badge { position: absolute; top: 5px; right: 5px; }
.purpose-badge { position: absolute; top: 5px; left: 5px; max-width: calc(100% - 54px); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; background: var(--mc-surface); color: var(--mc-text); }
.tile-actions { position: absolute; left: 0; right: 0; bottom: 0; display: flex; gap: 4px; justify-content: space-between; padding: 4px; background: linear-gradient(to top, rgba(0,0,0,.55), rgba(0,0,0,0)); }
.tile-btn { border: 0; border-radius: 8px; padding: 4px 7px; font-size: 11px; font-weight: 700; background: var(--mc-surface); color: var(--mc-text); display: inline-flex; align-items: center; gap: 3px; }
.tile-btn.danger { color: var(--mc-danger); margin-left: auto; }
.hidden-input { display: none; }
.photo-sheet { max-width: 900px; }
.photo-body { display: grid; place-items: center; }
.photo-body img { max-width: 100%; max-height: 40dvh; object-fit: contain; border-radius: 12px; }
.purpose-row { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.purpose-chip { border: 1px solid var(--mc-border); background: var(--mc-surface); color: var(--mc-text); border-radius: 999px; padding: 6px 11px; font-size: 12px; font-weight: 700; }
.purpose-chip.active { border-color: var(--mc-primary); background: var(--mc-primary-soft); color: var(--mc-primary-strong); }
.purpose-chip:disabled { opacity: .55; }
@media (min-width: 900px) {
  .photos-card { padding: 15px; }
  .cover-box { width: 104px; height: 104px; }
  .photo-grid { grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); gap: 10px; }
  .tile-btn { font-size: 12px; padding: 5px 9px; }
  .pending-thumb { width: 56px; height: 56px; }
  .photo-body img { max-height: 46dvh; }
}
</style>
