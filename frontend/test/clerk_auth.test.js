import { describe, it, expect, vi, beforeEach } from 'vitest'
import {
  getClerkFrontendApi,
  getPostAuthRedirectPath,
  loadClerkSDK,
  initiateClerkGoogleAuth,
  checkAndSyncClerkSession,
  confirmClerkAccountLink,
  cancelClerkAccountLink,
  signOutClerkSession,
} from '../lib/clerkAuth'
import api from '../lib/api'

const mockLoad = vi.fn()
const mockOpenSignIn = vi.fn()
const mockOpenSignUp = vi.fn()
const mockAddListener = vi.fn()
const mockSignOut = vi.fn()
const mockGetToken = vi.fn()
const mockSignInRedirect = vi.fn()
const mockSignUpRedirect = vi.fn()
const mockHandleRedirectCallback = vi.fn()

let mockClerkInstance = null

vi.mock('@clerk/clerk-js', () => ({
  Clerk: vi.fn(function (key) {
    mockClerkInstance = {
      publishableKey: key,
      loaded: false,
      session: null,
      environment: {},
      frontendApi: 'example.clerk.accounts.dev',
      load: async (opts) => {
        await mockLoad(key, opts)
        mockClerkInstance.loaded = true
      },
      openSignIn: mockOpenSignIn,
      openSignUp: mockOpenSignUp,
      addListener: mockAddListener,
      signOut: mockSignOut,
      handleRedirectCallback: mockHandleRedirectCallback,
      client: {
        signIn: { authenticateWithRedirect: mockSignInRedirect },
        signUp: { authenticateWithRedirect: mockSignUpRedirect },
      },
    }
    return mockClerkInstance
  }),
}))

vi.mock('../lib/api', () => ({
  default: {
    post: vi.fn(),
  },
}))

describe('clerkAuth bundled Core 3 helper', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    sessionStorage.clear()
    delete process.env.NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY
    delete window.Clerk
    window.history.replaceState({}, '', '/login')
  })

  it('decodes Frontend API domain from publishable key', () => {
    expect(getClerkFrontendApi('pk_test_ZXhhbXBsZS5jbGVyay5hY2NvdW50cy5kZXYk')).toBe('example.clerk.accounts.dev')
    expect(getClerkFrontendApi('  "pk_test_ZXhhbXBsZS5jbGVyay5hY2NvdW50cy5kZXYk"  ')).toBe('example.clerk.accounts.dev')
  })

  it('throws clear error when publishable key is missing', async () => {
    await expect(loadClerkSDK('')).rejects.toThrow(/NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY/i)
  })

  it('initializes bundled Clerk Core 3 SDK headlessly with SPA routers and no external script tags', async () => {
    const appendSpy = vi.spyOn(document.head, 'appendChild')
    process.env.NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY = 'pk_test_dGVzdC1kb21haW4uY2xlcmsk'

    const clerk = await loadClerkSDK()
    expect(clerk).toBeDefined()
    expect(clerk.loaded).toBe(true)
    expect(mockLoad).toHaveBeenCalledWith(
      'pk_test_dGVzdC1kb21haW4uY2xlcmsk',
      expect.objectContaining({
        routerPush: expect.any(Function),
        routerReplace: expect.any(Function),
      })
    )
    expect(appendSpy).not.toHaveBeenCalled()
    appendSpy.mockRestore()
  })

  it('redirects directly to Google OAuth account chooser for signIn and signUp without UI modal', async () => {
    mockLoad.mockResolvedValue(undefined)
    const signInRes = await initiateClerkGoogleAuth({
      mode: 'signIn',
      clerkPublishableKey: 'pk_test_ZGlyZWN0LWdvb2dsZS1yZWRpcmVjdCQ=',
    })

    expect(mockOpenSignIn).not.toHaveBeenCalled()
    expect(mockSignInRedirect).toHaveBeenCalledWith({
      strategy: 'oauth_google',
      redirectUrl: 'http://localhost:3000/login?sso_callback=1',
      redirectUrlComplete: 'http://localhost:3000/login?sso_complete=1',
      oidcPrompt: 'select_account',
    })
    expect(signInRes).toEqual({ redirected: true })

    window.history.replaceState({}, '', '/signup')
    const signUpRes = await initiateClerkGoogleAuth({
      mode: 'signUp',
      companyName: 'Sunrise Clinic',
      clerkPublishableKey: 'pk_test_c2lnbnVwLXJlZGlyZWN0JA==',
    })

    expect(mockOpenSignUp).not.toHaveBeenCalled()
    expect(mockSignUpRedirect).toHaveBeenCalledWith({
      strategy: 'oauth_google',
      redirectUrl: 'http://localhost:3000/signup?sso_callback=1',
      redirectUrlComplete: 'http://localhost:3000/signup?sso_complete=1',
      oidcPrompt: 'select_account',
    })
    expect(signUpRes).toEqual({ redirected: true })
  })

  it('does not invoke unbundled Clerk UI modals in headless Core 3 mode when redirect method is missing', async () => {
    mockLoad.mockImplementation(async () => {
      mockClerkInstance.client.signIn = {}
      mockClerkInstance.client.signUp = {}
    })
    const onError = vi.fn()

    await expect(
      initiateClerkGoogleAuth({
        mode: 'signIn',
        clerkPublishableKey: 'pk_test_bm8tdWktbW9kYWwtZmFsbGJhY2sk',
        onError,
      })
    ).rejects.toThrow(/Google OAuth redirect is unavailable/i)
    expect(mockOpenSignIn).not.toHaveBeenCalled()
    expect(onError).toHaveBeenCalled()
  })

  it('syncs existing active Clerk session directly without redirect', async () => {
    mockGetToken.mockResolvedValue('clerk_jwt_123')
    mockLoad.mockImplementation(async () => {
      mockClerkInstance.session = { getToken: mockGetToken }
    })
    api.post.mockResolvedValueOnce({
      data: {
        token: 'booka_jwt_abc',
        user: { role: 'tenant_admin', tenant_id: 7 },
        tenant: { slug: 'acme-clinic' },
      },
    })

    const onSuccess = vi.fn()
    const res = await initiateClerkGoogleAuth({
      clerkPublishableKey: 'pk_test_YWN0aXZlLXNlc3Npb24k',
      companyName: 'Acme Clinic',
      onSuccess,
    })

    expect(mockSignInRedirect).not.toHaveBeenCalled()
    expect(api.post).toHaveBeenCalledWith('/auth/clerk/sync', {
      token: 'clerk_jwt_123',
      company_name: 'Acme Clinic',
    })
    expect(localStorage.getItem('token')).toBe('booka_jwt_abc')
    expect(onSuccess).toHaveBeenCalledWith(res)
  })

  it('handles returning Google OAuth callback via handleRedirectCallback, cleans URL, and ignores stale session_ended', async () => {
    mockLoad.mockResolvedValue(undefined)
    mockGetToken.mockResolvedValue('clerk_jwt_return')
    mockHandleRedirectCallback.mockImplementation(async (params) => {
      expect(params.signInForceRedirectUrl).toBe('http://localhost:3000/login?sso_complete=1')
      expect(params.signUpForceRedirectUrl).toBe('http://localhost:3000/login?sso_complete=1')
      mockClerkInstance.session = { getToken: mockGetToken }
    })

    window.history.replaceState({}, '', '/login?notice=session_ended')
    const skipped = await checkAndSyncClerkSession({
      clerkPublishableKey: 'pk_test_c2Vzc2lvbi1lbmRlZCQ=',
    })
    expect(skipped).toBeNull()

    window.history.replaceState({}, '', '/login?sso_callback=1')
    api.post.mockResolvedValueOnce({
      data: {
        token: 'booka_jwt_return',
        user: { role: 'staff', tenant_id: 9 },
        tenant: { slug: 'beta-clinic' },
      },
    })

    const synced = await checkAndSyncClerkSession({
      clerkPublishableKey: 'pk_test_c2Vzc2lvbi1lbmRlZCQ=',
    })
    expect(mockHandleRedirectCallback).toHaveBeenCalled()
    expect(synced?.token).toBe('booka_jwt_return')
    expect(localStorage.getItem('token')).toBe('booka_jwt_return')
    expect(localStorage.getItem('tenant')).toBe('beta-clinic')
    expect(getPostAuthRedirectPath(synced)).toBe('/t/beta-clinic/admin/dashboard')
    expect(getPostAuthRedirectPath({ user: { role: 'platform_admin' } })).toBe('/platform/dashboard')

    await signOutClerkSession()
    expect(mockSignOut).toHaveBeenCalledWith(expect.any(Function))
    expect(sessionStorage.getItem('booka_clerk_logged_out')).toBe('1')
  })

  it('deduplicates concurrent checkAndSyncClerkSession calls during OAuth signup callback', async () => {
    mockLoad.mockResolvedValue(undefined)
    mockGetToken.mockResolvedValue('clerk_jwt_signup')
    mockHandleRedirectCallback.mockImplementation(async () => {
      mockClerkInstance.session = { getToken: mockGetToken }
    })
    sessionStorage.setItem(
      'booka_clerk_pending_sync',
      JSON.stringify({ tenant: '', companyName: 'Sunrise Clinic', mode: 'signUp', ts: Date.now() })
    )
    window.history.replaceState({}, '', '/signup?sso_callback=1')

    api.post.mockResolvedValueOnce({
      data: {
        token: 'booka_jwt_signup',
        is_new_account: true,
        user: { role: 'tenant_admin', tenant_id: 14 },
        tenant: { id: 14, slug: 'sunrise-clinic', name: 'Sunrise Clinic' },
      },
    })

    const [first, second] = await Promise.all([
      checkAndSyncClerkSession({ clerkPublishableKey: 'pk_test_ZGVkdXAtdGVzdCQ=' }),
      checkAndSyncClerkSession({ clerkPublishableKey: 'pk_test_ZGVkdXAtdGVzdCQ=' }),
    ])

    expect(api.post).toHaveBeenCalledTimes(1)
    expect(first).toEqual(second)
    expect(getPostAuthRedirectPath(first)).toBe('/t/sunrise-clinic/admin/dashboard')
  })

  it('surfaces clear callback error without crashing UI modals when OAuth requires 2FA in headless mode', async () => {
    mockLoad.mockImplementation(async () => {
      mockClerkInstance.client.signIn = { status: 'needs_second_factor' }
    })
    mockHandleRedirectCallback.mockImplementation(async (_params, customNavigate) => {
      await customNavigate('http://localhost:3000/login#/factor-two')
    })

    window.history.replaceState({}, '', '/login?sso_callback=1')
    const onError = vi.fn()
    const res = await checkAndSyncClerkSession({
      clerkPublishableKey: 'pk_test_MmZhLWhlYWRsZXNzJA==',
      onError,
    })

    expect(res).toBeNull()
    expect(mockOpenSignIn).not.toHaveBeenCalled()
    expect(onError).toHaveBeenCalledWith(expect.stringMatching(/Two-factor or new-device verification/i))
  })

  it('recovers when Clerk reports session_exists during Google sign-in for already signed-in user', async () => {
    mockGetToken.mockResolvedValue('clerk_jwt_existing')
    mockLoad.mockImplementation(async () => {
      mockClerkInstance.session = null
    })
    mockSignInRedirect.mockRejectedValueOnce({
      errors: [{ code: 'session_exists', message: 'You are already signed in' }],
    })
    mockClerkInstance = null
    const mockSetActive = vi.fn(async () => {
      mockClerkInstance.session = { getToken: mockGetToken }
    })

    const origClerk = (await import('@clerk/clerk-js')).Clerk
    origClerk.mockImplementationOnce(function (key) {
      mockClerkInstance = {
        publishableKey: key,
        loaded: false,
        session: null,
        environment: {},
        frontendApi: 'example.clerk.accounts.dev',
        load: async (opts) => {
          await mockLoad(key, opts)
          mockClerkInstance.loaded = true
        },
        setActive: mockSetActive,
        client: {
          sessions: [{ id: 'sess_existing_1' }],
          signIn: { authenticateWithRedirect: mockSignInRedirect },
          signUp: { authenticateWithRedirect: mockSignUpRedirect },
        },
      }
      return mockClerkInstance
    })

    api.post.mockResolvedValueOnce({
      data: {
        token: 'booka_jwt_existing',
        is_new_account: false,
        user: { role: 'tenant_admin', tenant_id: 22 },
        tenant: { slug: 'mombasa-dental' },
      },
    })

    const res = await initiateClerkGoogleAuth({
      mode: 'signIn',
      clerkPublishableKey: 'pk_test_ZXhpc3Rpbmctc2Vzc2lvbiQ=',
    })

    expect(mockSetActive).toHaveBeenCalledWith({ session: { id: 'sess_existing_1' } })
    expect(res?.token).toBe('booka_jwt_existing')
    expect(localStorage.getItem('tenant')).toBe('mombasa-dental')
  })

  it('surfaces helpful message if Clerk stops at needs_first_factor for an existing email account', async () => {
    mockLoad.mockImplementation(async () => {
      mockClerkInstance.client.signIn = { status: 'needs_first_factor' }
    })
    mockHandleRedirectCallback.mockImplementation(async (_params, customNavigate) => {
      await customNavigate('http://localhost:3000/login#/factor-one')
    })

    window.history.replaceState({}, '', '/login?sso_callback=1')
    const onError = vi.fn()
    const res = await checkAndSyncClerkSession({
      clerkPublishableKey: 'pk_test_Zmlyc3QtZmFjdG9yJA==',
      onError,
    })

    expect(res).toBeNull()
    expect(onError).toHaveBeenCalledWith(expect.stringMatching(/already exists/i))
  })

  it('prompts link confirmation via onLinkRequired, links on confirmClerkAccountLink, and cancels cleanly', async () => {
    mockGetToken.mockResolvedValue('clerk_jwt_link')
    mockLoad.mockImplementation(async () => {
      mockClerkInstance.session = { getToken: mockGetToken }
    })

    api.post.mockResolvedValueOnce({
      data: {
        link_required: true,
        provider: 'google',
        email: 'leitichdev@gmail.com',
        tenant: { slug: 'nakuru-care', name: 'Nakuru Care' },
      },
    })

    const onLinkRequired = vi.fn()
    const onSuccess = vi.fn()

    await initiateClerkGoogleAuth({
      mode: 'signIn',
      clerkPublishableKey: 'pk_test_bGluay1wcm9tcHQk',
      onLinkRequired,
      onSuccess,
    })

    expect(api.post).toHaveBeenCalledWith('/auth/clerk/sync', {
      token: 'clerk_jwt_link',
      company_name: '',
      require_link_confirmation: true,
    })
    expect(onLinkRequired).toHaveBeenCalledWith(
      expect.objectContaining({
        link_required: true,
        email: 'leitichdev@gmail.com',
      })
    )
    expect(onSuccess).not.toHaveBeenCalled()
    expect(localStorage.getItem('token')).toBeNull()

    // Confirm linking -> sends confirm_link: true and saves Booka token
    api.post.mockResolvedValueOnce({
      data: {
        token: 'booka_jwt_linked',
        user: { role: 'tenant_admin', tenant_id: 5 },
        tenant: { slug: 'nakuru-care', name: 'Nakuru Care' },
      },
    })

    await confirmClerkAccountLink({ password: 'ExistingPassword123!', onSuccess })
    expect(api.post).toHaveBeenLastCalledWith('/auth/clerk/sync', {
      token: 'clerk_jwt_link',
      company_name: '',
      link_password: 'ExistingPassword123!',
      confirm_link: true,
    })
    expect(localStorage.getItem('token')).toBe('booka_jwt_linked')
    expect(onSuccess).toHaveBeenCalled()

    await cancelClerkAccountLink()
    expect(mockSignOut).toHaveBeenCalled()
  })

  it('forwards invite_token query param when syncing invited staff Clerk session', async () => {
    mockGetToken.mockResolvedValue('clerk_jwt_invited')
    mockLoad.mockImplementation(async () => {
      mockClerkInstance.session = { getToken: mockGetToken }
    })
    window.history.replaceState({}, '', '/login?invite_token=inv_secret_777')
    api.post.mockResolvedValueOnce({
      data: {
        token: 'booka_jwt_invited',
        user: { role: 'staff', tenant_id: 9 },
        tenant: { slug: 'westlands', name: 'Westlands' },
      },
    })

    await initiateClerkGoogleAuth({
      mode: 'signIn',
      tenant: 'westlands',
      clerkPublishableKey: 'pk_test_aW52aXRlZA==',
    })

    expect(api.post).toHaveBeenLastCalledWith('/t/westlands/auth/clerk/sync', {
      token: 'clerk_jwt_invited',
      company_name: '',
      invite_token: 'inv_secret_777',
    })
  })
})
