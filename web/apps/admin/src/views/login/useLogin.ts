import { onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { ApiError, siteApi } from '@cs/api-sdk'
import { getTenantCode, isPlatform, setTenantCode } from '@cs/shared'
import { useUserStore } from '@/stores/user'
import { useMenuStore } from '@/stores/menu'

export function useLogin() {
  const route = useRoute()
  const router = useRouter()
  const userStore = useUserStore()
  const menuStore = useMenuStore()

  const formRef = ref<FormInstance>()
  const loading = ref(false)
  const detecting = ref(false)
  const detectedSite = ref<{ code: string; name: string } | null>(null)
  const form = reactive({
    tenantCode: getTenantCode(),
    identifier: '',
    password: '',
  })

  // 域名区分模式：按当前访问域名解析站点，自动填充并隐藏站点编码输入。
  onMounted(async () => {
    if (isPlatform) {
      return
    }
    detecting.value = true
    try {
      const site = await siteApi.publicSite()
      const host = window.location.hostname.toLowerCase()
      if (site?.code && site.domains?.some((item) => item.domain === host)) {
        form.tenantCode = site.code
        setTenantCode(site.code)
        detectedSite.value = { code: site.code, name: site.name || site.title }
      }
    } catch {
      // 域名未绑定站点时保持手动输入站点编码。
    } finally {
      detecting.value = false
    }
  })

  const rules: FormRules = {
    tenantCode: [{ required: true, message: '请输入站点编码', trigger: 'blur' }],
    identifier: [{ required: true, message: '请输入登录账号', trigger: 'blur' }],
    password: [
      { required: true, message: '请输入密码', trigger: 'blur' },
      { min: 6, message: '密码至少 6 位', trigger: 'blur' },
    ],
  }

  const showDemo = import.meta.env.DEV

  async function submit() {
    if (loading.value) {
      return
    }
    const valid = await formRef.value?.validate().catch(() => false)
    if (!valid) {
      return
    }
    loading.value = true
    try {
      if (!isPlatform) {
        setTenantCode(form.tenantCode)
      }
      await userStore.login({ identifier: form.identifier.trim(), password: form.password })
      await menuStore.load(router)
      ElMessage.success('登录成功')
      const redirect = (route.query.redirect as string) || '/dashboard'
      await router.replace(redirect)
    } catch (err) {
      // 租户过期后登录会被拦截，跳转到过期页展示到期时间与平台客服联系方式。
      if (!isPlatform && err instanceof ApiError && err.message.includes('已过期')) {
        await router.replace('/expired')
        return
      }
      ElMessage.error(err instanceof Error ? err.message : '登录失败，请稍后重试')
    } finally {
      loading.value = false
    }
  }

  return { formRef, loading, detecting, detectedSite, form, rules, showDemo, submit }
}
