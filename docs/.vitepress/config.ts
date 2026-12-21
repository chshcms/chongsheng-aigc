import { defineConfig } from 'vitepress'

export default defineConfig({
  lang: 'zh-CN',
  title: '崇胜AIGC',
  description: '多租户 AI 应用中台：应用市场、装修、计费、智能体与知识库',
  cleanUrls: true,
  themeConfig: {
    nav: [
      { text: '首页', link: '/' },
      { text: '快速开始', link: '/09-quickstart' },
      { text: '架构', link: '/01-architecture' },
      { text: '发布验证', link: '/11-release-verification' },
      { text: '路线图', link: '/07-roadmap' },
    ],
    sidebar: [
      {
        text: '开始',
        items: [
          { text: '文档索引', link: '/' },
          { text: '快速开始', link: '/09-quickstart' },
          { text: '常见问题', link: '/10-faq' },
          { text: '发布验证', link: '/11-release-verification' },
          { text: '手动更新指南', link: '/13-upgrade' },
        ],
      },
      {
        text: '设计文档',
        items: [
          { text: '整体架构', link: '/01-architecture' },
          { text: '后端设计', link: '/02-backend' },
          { text: '插件与应用市场', link: '/03-plugin-market' },
          { text: '页面装修', link: '/04-page-builder' },
          { text: '数据模型', link: '/05-data-model' },
          { text: '前端设计', link: '/06-frontend' },
          { text: '路线图', link: '/07-roadmap' },
          { text: '工程与运维', link: '/08-engineering' },
          { text: '子进程应用开发教程', link: '/12-plugin-process-dev' },
        ],
      },
    ],
    outline: { level: [2, 3], label: '本页目录' },
    docFooter: { prev: '上一页', next: '下一页' },
    darkModeSwitchLabel: '主题',
    returnToTopLabel: '回到顶部',
    lastUpdated: { text: '最后更新' },
  },
})
