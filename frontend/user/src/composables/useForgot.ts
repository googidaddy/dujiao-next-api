import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useUserAuthStore } from '../stores/userAuth'
import { useI18n } from 'vue-i18n'
import { debounceAsync } from '../utils/debounce'
import { useAppStore } from '../stores/app'
import type { CaptchaPayload } from '../api'
import ImageCaptcha from '../components/captcha/ImageCaptcha.vue'
import TurnstileCaptcha from '../components/captcha/TurnstileCaptcha.vue'
import { useFormValidation } from './useFormValidation'
import { AUTH_TUTORIAL_PATH, checkRegistrationPassword } from '../utils/registrationInput'

/**
 * 找回密码页共享逻辑（classic + vault + atelier 三模板共用）。
 */
export function useForgot() {
  const router = useRouter()
  const userAuthStore = useUserAuthStore()
  const appStore = useAppStore()
  const { t } = useI18n()

  const brandSiteName = computed(() => {
    const siteName = String(appStore.config?.brand?.site_name || '').trim()
    return siteName !== '' ? siteName : '麦门商店'
  })

  const emailVerificationEnabled = computed(() => appStore.config?.email_verification_enabled !== false)
  const tutorialLink = AUTH_TUTORIAL_PATH

  const email = ref('')
  const code = ref('')
  const newPassword = ref('')
  const showNewPassword = ref(false)
  const error = ref('')
  const codeSentNotice = ref('')
  const sending = ref(false)
  const countdown = ref(0)
  const captchaPayload = ref<CaptchaPayload>({})
  const turnstileToken = ref('')
  const imageCaptchaRef = ref<InstanceType<typeof ImageCaptcha> | null>(null)
  const turnstileRef = ref<InstanceType<typeof TurnstileCaptcha> | null>(null)
  let timer: number | undefined

  const formValidation = useFormValidation(['email', 'newPassword'])
  formValidation.addRule('email', formValidation.requiredRule())
  formValidation.addRule('email', formValidation.emailRule())
  formValidation.addRule('newPassword', formValidation.requiredRule())
  formValidation.addRule('newPassword', (value: string) => {
    const issue = checkRegistrationPassword(value)
    if (issue === 'too_short') return t('formValidation.passwordTooShort', { min: 8 })
    if (issue === 'missing_complexity') return t('auth.register.passwordHint')
    return null
  })

  const captchaConfig = computed(() => appStore.config?.captcha || null)
  const captchaProvider = computed(() => String(captchaConfig.value?.provider || 'none'))
  const sendCodeCaptchaEnabled = computed(() => !!captchaConfig.value?.scenes?.reset_send_code && captchaProvider.value !== 'none')
  const turnstileSiteKey = computed(() => String(captchaConfig.value?.turnstile?.site_key || ''))

  const startCountdown = () => {
    countdown.value = 60
    timer = window.setInterval(() => {
      countdown.value -= 1
      if (countdown.value <= 0 && timer) {
        clearInterval(timer)
        timer = undefined
      }
    }, 1000)
  }

  const getCaptchaPayload = (): CaptchaPayload | undefined => {
    if (!sendCodeCaptchaEnabled.value) return undefined
    if (captchaProvider.value === 'image') {
      return {
        captcha_id: captchaPayload.value.captcha_id || '',
        captcha_code: captchaPayload.value.captcha_code || '',
      }
    }
    if (captchaProvider.value === 'turnstile') {
      return {
        turnstile_token: turnstileToken.value,
      }
    }
    return undefined
  }

  const handleCaptchaConfigStale = async () => {
    await appStore.loadConfig(true)
    captchaPayload.value = {}
    turnstileToken.value = ''
  }

  const touchForgotEmail = () => {
    email.value = email.value.trim()
    formValidation.touchField('email', email.value)
  }

  const performSendCode = async () => {
    error.value = ''
    codeSentNotice.value = ''
    email.value = email.value.trim()
    if (!email.value) {
      error.value = t('auth.forgot.errors.emailRequired')
      return
    }
    formValidation.touchField('email', email.value)
    if (formValidation.hasError('email')) {
      error.value = formValidation.getError('email')
      return
    }
    if (countdown.value > 0) return

    if (sendCodeCaptchaEnabled.value && captchaProvider.value === 'image') {
      if (!captchaPayload.value.captcha_id || !captchaPayload.value.captcha_code) {
        error.value = t('auth.common.captchaRequired')
        return
      }
    }
    if (sendCodeCaptchaEnabled.value && captchaProvider.value === 'turnstile') {
      if (!turnstileToken.value) {
        error.value = t('auth.common.captchaRequired')
        return
      }
    }

    sending.value = true
    try {
      await userAuthStore.sendVerifyCode({
        email: email.value,
        purpose: 'reset',
        captcha_payload: getCaptchaPayload(),
      })
      codeSentNotice.value = t('auth.forgot.codeSentNotice')
      startCountdown()
    } catch (err: any) {
      error.value = err.message || t('auth.forgot.errors.sendCodeFailed')
      if (captchaProvider.value === 'image') {
        imageCaptchaRef.value?.refresh()
      }
      if (captchaProvider.value === 'turnstile') {
        turnstileRef.value?.reset()
        turnstileToken.value = ''
      }
    } finally {
      sending.value = false
    }
  }

  const performReset = async () => {
    error.value = ''
    email.value = email.value.trim()
    code.value = code.value.trim()
    if (!email.value || !code.value || !newPassword.value) return
    const valid = formValidation.validateAll({
      email: email.value,
      newPassword: newPassword.value,
    })
    if (!valid) {
      error.value = formValidation.getError('newPassword') || formValidation.getError('email')
      return
    }
    try {
      await userAuthStore.forgotPassword({
        email: email.value,
        code: code.value,
        new_password: newPassword.value
      })
      router.push('/auth/login')
    } catch (err: any) {
      error.value = err.message || t('auth.forgot.errors.resetFailed')
    }
  }

  const handleSendCode = debounceAsync(performSendCode, 200)
  const handleReset = debounceAsync(performReset, 200)

  onMounted(async () => {
    await appStore.loadConfig(true)
  })

  return {
    userAuthStore,
    brandSiteName,
    emailVerificationEnabled,
    tutorialLink,
    email,
    code,
    newPassword,
    showNewPassword,
    error,
    codeSentNotice,
    sending,
    countdown,
    formValidation,
    touchForgotEmail,
    captchaPayload,
    turnstileToken,
    imageCaptchaRef,
    turnstileRef,
    captchaProvider,
    sendCodeCaptchaEnabled,
    turnstileSiteKey,
    handleCaptchaConfigStale,
    handleSendCode,
    handleReset,
  }
}
