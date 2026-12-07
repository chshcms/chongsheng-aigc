<script setup lang="ts">
// 数字人移动端界面（Web 复刻）：与 WAP 真机 digital-view 同一套结构、配色与字号，
// 供装修后台的手机版画布做样式浏览，不发起任何业务请求。
defineProps<{ title?: string; subtitle?: string }>()
</script>

<template>
  <div class="page">
    <div class="head">
      <span class="title">{{ title || '数字人' }}</span>
      <span class="sub">{{ subtitle || '填写形象图片，按文本或音频驱动生成数字人视频' }}</span>
    </div>

    <div class="card">
      <div class="label-row">
        <span class="label">形象图片地址</span>
        <span class="required">必填</span>
      </div>
      <div class="input"><span class="input-placeholder">填写公网可访问的图片 URL</span></div>
      <span class="hint">WAP 端暂不支持直接上传，可先在站点上传后复制图片地址</span>

      <div class="label-row">
        <span class="label">驱动文本</span>
        <span class="optional">音频二选一</span>
      </div>
      <div class="textarea"><span class="input-placeholder">填写希望数字人讲述的内容，留空则使用音频驱动</span></div>
      <span class="counter">0/300</span>

      <div class="label-row">
        <span class="label">驱动音频地址</span>
        <span class="optional">可选</span>
      </div>
      <div class="input"><span class="input-placeholder">填写音频 URL，可与文本二选一</span></div>

      <div class="submit"><span class="submit-text">开始生成</span></div>
      <span class="hint center">填写形象图片地址，并至少填写驱动文本或音频</span>
    </div>

    <div class="card">
      <span class="section-title">使用说明</span>
      <span class="tip">1. 形象图片建议使用正面清晰的人像，背景简洁。</span>
      <span class="tip">2. 驱动文本与驱动音频至少填写一项。</span>
      <span class="tip">3. 生成时间与视频时长相关，请保持页面打开。</span>
    </div>
  </div>
</template>

<style scoped>
/* 取值与 WAP 端 digital-view 一致：背景 #f6f8fc、卡片 16px 圆角、正文 10~14px。 */
.page {
  display: flex;
  flex-direction: column;
  min-height: auto;
  /* 页面内间距由应用容器下发（默认上 14、右 16、下 32、左 16），与 WAP 真机一致。 */
  padding: var(--app-pad-top, 14px) var(--app-pad-right, 16px) var(--app-pad-bottom, 32px) var(--app-pad-left, 16px);
  background: #f6f8fc;
}
.head {
  display: flex;
  flex-direction: column;
  padding: 4px 2px 14px;
}
.title {
  color: #1c2837;
  font-size: 22px;
  font-weight: bold;
}
.sub {
  margin-top: 6px;
  color: #7a8796;
  font-size: 11px;
  line-height: 17px;
}
.card {
  display: flex;
  flex-direction: column;
  margin-bottom: 12px;
  padding: 16px;
  border: 1px solid #e7ebf2;
  border-radius: 16px;
  background: #ffffff;
}
.label-row {
  display: flex;
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
  margin-top: 12px;
  margin-bottom: 7px;
}
.label {
  color: #7a8796;
  font-size: 12px;
}
.required {
  padding: 2px 8px;
  border-radius: 10px;
  background: #f6f8fc;
  color: #2f6bff;
  font-size: 10px;
}
.optional {
  color: #7a8796;
  font-size: 10px;
}
.input {
  display: flex;
  flex-direction: row;
  align-items: center;
  height: 44px;
  padding: 0 12px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.textarea {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 96px;
  padding: 10px 12px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.input-placeholder {
  color: #9aa7b6;
  font-size: 13px;
  line-height: 20px;
}
.counter {
  display: block;
  margin-top: 4px;
  align-self: flex-end;
  color: #7a8796;
  font-size: 10px;
}
.hint {
  display: block;
  margin-top: 6px;
  color: #7a8796;
  font-size: 10px;
}
.center {
  text-align: center;
}
.submit {
  display: flex;
  align-items: center;
  justify-content: center;
  margin-top: 16px;
  height: 44px;
  border-radius: 10px;
  background: #2f6bff;
}
.submit-text {
  color: #ffffff;
  font-size: 14px;
  font-weight: bold;
}
.section-title {
  color: #1c2837;
  font-size: 14px;
  font-weight: bold;
}
.tip {
  display: block;
  margin-top: 9px;
  color: #7a8796;
  font-size: 12px;
  line-height: 19px;
}
</style>
