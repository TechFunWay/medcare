<template>
  <!--
    列表里的药品名统一走这里：有 medicine:view 且药品没被删时，渲染成可点进「药品详情」的链接，
    用户在库存页 / 今日页 / 计划页都能一眼点到药那里去做入库、出库、盘点、停用等操作；
    没权限或药品已删除时退回普通文字，避免出现点了撞 403 或跳到空详情的死链。
  -->
  <component :is="as" class="med-name" :class="{ 'is-link': !!to }">
    <router-link v-if="to" :to="to" class="med-name-link" :title="hint" @click.stop>{{ label }}</router-link>
    <template v-else>{{ label }}</template>
  </component>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useBookStore } from '../stores/book'

const props = withDefaults(defineProps<{
  label: string
  medicineId?: number | string | null
  // 药品已被删除：不给链接，交由父级显示「药品已删除」与改计划的提示。
  missing?: boolean
  // 落点页签：库存相关的列表传 stock，直接落在能入库/出库的页面上。
  tab?: '' | 'info' | 'stock' | 'moves'
  // 渲染成什么标签：标题里原本是 <b> 的传 b，行内文案传 span，保持原有字重与排版。
  as?: 'b' | 'span'
}>(), { medicineId: 0, missing: false, tab: '', as: 'b' })

const book = useBookStore()
const hint = '查看药品详情（入库 / 出库 / 盘点 / 停用）'

const to = computed(() => {
  const id = Number(props.medicineId || 0)
  if (!id || props.missing || !book.canMedicineView) return ''
  return props.tab && props.tab !== 'info' ? '/medicines/' + id + '?tab=' + props.tab : '/medicines/' + id
})
</script>

<style scoped>
/* 字号字重交给所在行的标题样式（各页都是 .xxx-title b 这种写法），这里只加两点提示：
   虚线下划线表示可点，按下时给一层浅色底；负外边距把手机端热区撑大到约 30px 而不改变行的排版。 */
.med-name-link {
  color: inherit;
  text-decoration: none;
  border-bottom: 1px dashed var(--mc-border);
  padding: 6px 3px;
  margin: -6px -3px;
  border-radius: 5px;
  -webkit-tap-highlight-color: transparent;
}
.med-name-link:hover,
.med-name-link:focus-visible {
  color: var(--mc-primary-strong);
  border-bottom-color: var(--mc-primary-strong);
  outline: none;
}
.med-name-link:active {
  background: var(--mc-primary-soft);
}
</style>
