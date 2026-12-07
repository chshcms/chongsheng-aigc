<script setup lang="ts">
// AI 对话移动端界面（Web 复刻）：与 WAP 真机 chat-view 同一套结构、配色与字号，
// 供装修后台的手机版画布做样式浏览，不发起任何业务请求。
defineProps<{ title?: string; subtitle?: string }>()
</script>

<template>
  <div class="page">
    <div class="head">
      <span class="title">{{ title || 'AI 对话' }}</span>
      <span class="sub">{{ subtitle || '新会话' }}</span>
    </div>

    <div class="messages">
      <div class="welcome">
        <span class="welcome-title">有什么可以帮你？</span>
        <span class="welcome-sub">支持多轮对话、文案写作、方案策划与代码问答</span>
        <div class="samples">
          <div class="sample"><span class="sample-text">帮我写一篇产品发布推文，语气轻快，包含标题和 3 个卖点</span></div>
          <div class="sample"><span class="sample-text">把这段话润色得更专业：我们这个工具能帮公司省钱</span></div>
          <div class="sample"><span class="sample-text">给我一份本周工作复盘框架，包含目标、进展和问题</span></div>
        </div>
      </div>

      <div class="row row-user">
        <div class="bubble bubble-user">
          <div class="bubble-lines">
            <span class="bubble-text-user">帮我写一篇产品发布推文，语气轻快，包含标题和 3 个卖点</span>
          </div>
        </div>
      </div>
      <div class="row row-ai">
        <div class="bubble bubble-ai">
          <div class="bubble-lines">
            <span class="bubble-text-ai">标题：让创意提前一步落地</span>
            <span class="bubble-text-ai">卖点一：一句话生成完整文案</span>
            <span class="bubble-text-ai">卖点二：多轮对话随时调整语气</span>
          </div>
        </div>
      </div>
    </div>

    <div class="composer">
      <div class="composer-model">
        <div class="model-field">
          <div class="model-logo"><span class="model-logo-text">A</span></div>
          <span class="model-name">选择模型</span>
          <span class="model-caret">▾</span>
        </div>
      </div>
      <div class="input">
        <span class="input-placeholder">输入你的问题，支持换行</span>
      </div>
      <div class="composer-actions">
        <div class="send-btn"><span class="send-text">发送</span></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 取值与 WAP 端 chat-view 一致：背景 #f6f8fc、卡片 16px 圆角、正文 10~13px。 */
.page {
  display: flex;
  flex-direction: column;
  min-height: auto;
  /* 页面内间距由应用容器下发（默认上 14、右 16、下 32、左 16），与 WAP 真机一致。 */
  padding: var(--app-pad-top, 14px) var(--app-pad-right, 16px) var(--app-pad-bottom, 32px) var(--app-pad-left, 16px);
  background: #f6f8fc;
  color: #1c2837;
  font-size: 13px;
}
.head {
  display: flex;
  flex-direction: column;
  padding: 4px 2px 12px;
}
.title {
  color: #1c2837;
  font-size: 20px;
  font-weight: bold;
}
.sub {
  margin-top: 4px;
  color: #7a8796;
  font-size: 10px;
}
.messages {
  display: flex;
  flex-direction: column;
  flex: 1;
}
.welcome {
  display: flex;
  flex-direction: column;
  align-items: center;
  margin-top: 8px;
  padding: 22px;
  border-radius: 16px;
  background: #ffffff;
}
.welcome-title {
  color: #1c2837;
  font-size: 18px;
  font-weight: bold;
}
.welcome-sub {
  margin-top: 8px;
  color: #7a8796;
  font-size: 11px;
  text-align: center;
}
.samples {
  display: flex;
  flex-direction: column;
  margin-top: 16px;
  width: 100%;
}
.sample {
  margin-top: 8px;
  padding: 12px;
  border-radius: 10px;
  background: #f7f9fc;
}
.sample-text {
  color: #7a8796;
  font-size: 12px;
  line-height: 19px;
}
.row {
  display: flex;
  flex-direction: row;
  margin-top: 12px;
}
.row-user {
  justify-content: flex-end;
}
.row-ai {
  justify-content: flex-start;
}
.bubble {
  display: flex;
  flex-direction: column;
  max-width: 82%;
  padding: 11px 14px;
  border-radius: 16px;
}
.bubble-lines {
  display: flex;
  flex-direction: column;
  width: 100%;
}
.bubble-user {
  background: #2f6bff;
}
.bubble-ai {
  border: 1px solid #e7ebf2;
  background: #ffffff;
}
.bubble-text-user {
  color: #ffffff;
  font-size: 13px;
  line-height: 22px;
}
.bubble-text-ai {
  color: #1c2837;
  font-size: 13px;
  line-height: 22px;
}
.composer {
  display: flex;
  flex-direction: column;
  margin-top: 12px;
  padding: 12px;
  border: 1px solid #e7ebf2;
  border-radius: 16px;
  background: #ffffff;
}
.composer-model {
  display: flex;
  flex-direction: row;
  margin-bottom: 8px;
}
.model-field {
  display: flex;
  flex-direction: row;
  align-items: center;
  flex: 1;
  padding: 9px 12px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.model-logo {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  margin-right: 8px;
  border-radius: 5px;
  background: #ffffff;
}
.model-logo-text {
  color: #2f6bff;
  font-size: 11px;
  font-weight: bold;
}
.model-name {
  flex: 1;
  color: #1c2837;
  font-size: 13px;
}
.model-caret {
  color: #7a8796;
  font-size: 11px;
}
.input {
  display: flex;
  flex-direction: column;
  min-height: 44px;
  padding: 10px 12px;
  border-radius: 10px;
  background: #f7f9fc;
}
.input-placeholder {
  color: #9aa7b6;
  font-size: 13px;
  line-height: 20px;
}
.composer-actions {
  display: flex;
  flex-direction: row;
  justify-content: flex-end;
  margin-top: 8px;
}
.send-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 8px 20px;
  border-radius: 10px;
  background: #2f6bff;
}
.send-text {
  color: #ffffff;
  font-size: 12px;
  font-weight: bold;
}
</style>
