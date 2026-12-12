<template>
  <Teleport to="body">
    <div v-if="support.show" class="support-backdrop" @click.self="support.dismiss()">
      <section class="support-card" role="dialog" aria-modal="true" aria-label="支持作者">
        <button class="icon-btn support-close" aria-label="关闭" @click="support.dismiss()"><AppIcon name="close" :size="18" /></button>
        <div class="support-icon"><AppIcon name="heart" :size="20" /></div>
        <h3>你觉得它值多少？</h3>
        <p class="support-desc">按你认可的价值支持，<b>不支持也不影响使用，全凭自愿</b>。</p>
        <button type="button" class="support-qr-btn" @click="qrZoom = true" aria-label="放大微信赞赏码">
          <img class="support-qr" :src="donateQr" alt="微信赞赏码" width="200" height="273" />
        </button>
        <div class="support-qr-tip">微信扫码赞赏 · 点按放大</div>
        <p class="support-note">已支付可点「已支持」发送一次匿名计数（与支付记录无关）</p>
        <p v-if="support.errorText" class="support-error">{{ support.errorText }}</p>
        <div class="support-actions">
          <button class="btn btn-outline" :disabled="support.sending" @click="support.dismiss()">暂不支持</button>
          <button class="btn btn-primary" :disabled="support.sending" @click="openAmount"><AppIcon v-if="!support.sending" name="heart" :size="14" />{{ support.sending ? '发送中…' : '已支持' }}</button>
        </div>
      </section>
    </div>

    <!-- 收款码放大层：展示微信支付完整画面，手机可长按保存 -->
    <div v-if="qrZoom" class="support-backdrop support-backdrop-top" @click.self="qrZoom = false">
      <section class="support-zoom" role="dialog" aria-modal="true" aria-label="微信赞赏码">
        <button class="icon-btn support-close" aria-label="关闭" @click="qrZoom = false"><AppIcon name="close" :size="18" /></button>
        <img :src="donateQr" alt="微信赞赏码" />
        <p>长按图片可保存，用微信扫码支持</p>
      </section>
    </div>

    <div v-if="amountOpen" class="support-backdrop support-backdrop-top" @click.self="closeAmount">
      <section class="support-card support-amount" role="dialog" aria-modal="true" aria-label="赞赏金额">
        <div class="sheet-head"><h2>赞赏金额</h2><button class="icon-btn" aria-label="关闭" @click="closeAmount"><AppIcon name="close" :size="18" /></button></div>
        <div class="field"><label>金额（元）</label><input v-model.number="amount" type="number" min="0" step="1" class="input" placeholder="例如：6" /></div>
        <p class="tiny muted">金额仅用于自愿统计，不做支付核验。</p>
        <div class="sheet-foot"><button class="btn btn-outline btn-block" :disabled="support.sending" @click="closeAmount">取消</button><button class="btn btn-primary btn-block" :disabled="support.sending || amount < 0" @click="confirmAmount">{{ support.sending ? '提交中…' : '确定' }}</button></div>
      </section>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import AppIcon from './AppIcon.vue'
import donateQr from '../assets/donate-wechat.png'
import { useSupportStore } from '../stores/support'
import { useUIStore } from '../stores/ui'

const support = useSupportStore()
const ui = useUIStore()
const amountOpen = ref(false)
const amount = ref(6)
// 收款码放大层：主弹窗只放到 200px，点按看完整画面（2026-12-11 定调：不裁剪，用微信支付原图）
const qrZoom = ref(false)

function openAmount() {
  support.markSupportedIntent()
  amount.value = 6
  amountOpen.value = true
}
function closeAmount() { if (!support.sending) amountOpen.value = false }
async function confirmAmount() {
  const ok = await support.markSupported(Number(amount.value) || 0)
  if (ok) { amountOpen.value = false; ui.showToast('感谢支持 ❤') }
}
</script>

<style scoped>
/* 统一口径（2026-12-09 定调、2026-12-11 补二维码尺寸）：
   标题「你觉得它值多少？」；说明「按你认可的价值支持，不支持也不影响使用，全凭自愿。」；
   容器 320px、收款码 200px 完整原图 + 点按放大 420px；说明与匿名计数注释各占一行不换行；
   375×667 一屏装下、弹窗内部不滚动。 */
.support-backdrop { position: fixed; inset: 0; z-index: 130; background: rgba(0, 0, 0, .45); display: flex; align-items: center; justify-content: center; padding: 16px; }
.support-backdrop-top { z-index: 140; }
.support-card { position: relative; width: 100%; max-width: 320px; max-height: 80dvh; overflow: hidden; background: var(--mc-surface); border: 1px solid var(--mc-border); border-radius: 20px; box-shadow: 0 24px 60px rgba(20,28,24,.26); padding: 18px 16px 14px; text-align: center; }
.support-amount { text-align: left; padding: 16px; }
.support-close { position: absolute; top: 8px; right: 8px; z-index: 2; }
.support-icon { width: 40px; height: 40px; margin: 0 auto 6px; border-radius: 13px; display: grid; place-items: center; background: var(--mc-primary-soft); color: var(--mc-primary); }
.support-card h3 { font-size: 15px; font-weight: 800; }
.support-desc { margin-top: 4px; font-size: 10px; line-height: 1.3; color: var(--mc-text-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.support-qr-btn { display: block; margin: 8px auto 0; padding: 0; border: 0; background: transparent; cursor: zoom-in; }
.support-qr { display: block; width: 200px; height: auto; max-width: 100%; padding: 5px; background: #fff; border: 1px solid var(--mc-border); border-radius: 10px; }
.support-qr-tip { font-size: 10px; line-height: 1.3; color: var(--mc-text-muted); }
.support-note { margin-top: 6px; font-size: 9px; line-height: 1.3; color: var(--mc-text-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.support-error { margin-top: 6px; font-size: 12px; color: var(--mc-danger); }
.support-actions { display: flex; gap: 8px; margin-top: 12px; }
.support-actions .btn { flex: 1 1 0; min-width: 0; min-height: 36px; padding: 0 10px; font-size: 13px; }
.support-zoom { position: relative; width: 100%; max-width: 420px; padding: 18px 16px 14px; background: var(--mc-surface); border: 1px solid var(--mc-border); border-radius: 18px; box-shadow: 0 24px 60px rgba(20,28,24,.3); text-align: center; }
.support-zoom img { display: block; width: 100%; max-width: 384px; height: auto; margin: 6px auto 0; background: #fff; border: 1px solid var(--mc-border); border-radius: 12px; }
.support-zoom p { margin-top: 8px; font-size: 11px; color: var(--mc-text-muted); }
</style>
