<template>
  <div class="times-field">
    <span v-for="(t, i) in list" :key="t + '-' + i" class="time-tag">
      {{ t }}
      <button type="button" class="tt-del" :aria-label="'删除 ' + t" @click="remove(i)">×</button>
    </span>
    <TimeField :model-value="''" placeholder="＋ 加时间" @update:model-value="append" />
    <span v-if="!list.length" class="tiny muted">还没选时间</span>
  </div>
</template>

<script setup lang="ts">
// 多个用药时间点：chips 展示，逐个用滚轮时间选择器添加（不再手输逗号文本）。
import { computed } from 'vue'
import TimeField from './TimeField.vue'

const props = defineProps<{ modelValue?: string }>()
const emit = defineEmits<{ (e: 'update:modelValue', value: string): void }>()

function parse(v?: string): string[] {
  return String(v || '').split(/[,，、\s]+/).map(x => x.trim()).filter(Boolean)
}
function minutesOf(t: string): number {
  const [h, m] = t.split(':')
  return Number(h || 0) * 60 + Number(m || 0)
}
const list = computed(() => parse(props.modelValue))
function append(v: string) {
  const cur = list.value
  if (!v || cur.includes(v)) return
  emit('update:modelValue', [...cur, v].sort((a, b) => minutesOf(a) - minutesOf(b)).join(', '))
}
function remove(i: number) {
  const cur = [...list.value]
  cur.splice(i, 1)
  emit('update:modelValue', cur.join(', '))
}
</script>

<style scoped>
.times-field { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-height: 46px; padding: 4px 0; }
.time-tag { display: inline-flex; align-items: center; gap: 2px; height: 32px; padding: 0 4px 0 10px; border-radius: 8px; background: var(--mc-primary-soft); color: var(--mc-primary-strong); font-size: 13px; font-weight: 700; font-variant-numeric: tabular-nums; }
.tt-del { display: inline-flex; align-items: center; justify-content: center; width: 22px; height: 22px; border: 0; border-radius: 6px; background: transparent; color: inherit; font-size: 15px; line-height: 1; }
.tt-del:hover { background: rgba(0, 0, 0, .07); }
.times-field :deep(.select-like) { width: auto; min-height: 32px; padding: 0 10px; border-radius: 8px; border-style: dashed; background: transparent; color: var(--mc-text-muted); font-size: 12.5px; font-weight: 700; }
.times-field :deep(.select-like:hover) { border-color: var(--mc-primary); color: var(--mc-primary-strong); }
</style>
