<script lang="ts">
  import { app } from '../lib/state.svelte'
  import { api } from '../lib/api'
  import { conditionalAvailable, passkeysSupported, signInWithPasskey } from '../lib/passkey'

  let username = $state('')
  let password = $state('')
  // An access code an admin made (App Review, say) instead of the password.
  let withCode = $state(false)
  let code = $state('')
  let error = $state('')
  let busy = $state(false)

  let passkeys = $state(false)
  let autofill: AbortController | undefined

  // Offer passkeys when the server has them: in the username field's
  // autofill where the browser can, and as a button.
  $effect(() => {
    if (!passkeysSupported()) return
    api
      .authOptions()
      .then(async (o) => {
        passkeys = o.passkeys
        if (!o.passkeys || !(await conditionalAvailable())) return
        autofill = new AbortController()
        const name = await signInWithPasskey('conditional', autofill.signal)
        if (name) await app.signedIn()
      })
      .catch(() => {})
    return () => autofill?.abort()
  })

  async function withPasskey() {
    autofill?.abort()
    busy = true
    error = ''
    try {
      await signInWithPasskey()
      await app.signedIn()
    } catch (err) {
      const e = err as Error
      error = e.name === 'NotAllowedError' || e.name === 'AbortError' ? '' : e.message
      busy = false
    }
  }

  function toggleCode() {
    withCode = !withCode
    error = ''
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    autofill?.abort()
    busy = true
    error = ''
    try {
      if (withCode) await app.signInWithCode(username, code)
      else await app.signIn(username, password)
    } catch (err) {
      error = (err as Error).message
      busy = false
    }
  }
</script>

<main class="login">
  <form onsubmit={submit} aria-labelledby="login-title">
    <div class="wire" aria-hidden="true"><i></i><b></b><b></b></div>
    <h1 id="login-title">Correspondent</h1>
    <label>
      <span>Username</span>
      <!-- svelte-ignore a11y_autofocus -->
      <input class="field" bind:value={username} autocomplete="username webauthn" autofocus required />
    </label>
    {#if withCode}
      <label>
        <span>Access code</span>
        <!-- svelte-ignore a11y_autofocus -->
        <input class="field code" bind:value={code} autocomplete="off" autocapitalize="none" spellcheck="false" autofocus required />
      </label>
    {:else}
      <label>
        <span>Password</span>
        <input class="field" type="password" bind:value={password} autocomplete="current-password" required />
      </label>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <button class="btn primary" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button>
    {#if passkeys && !withCode}
      <button type="button" class="btn passkey" disabled={busy} onclick={withPasskey}>Sign in with a passkey</button>
    {/if}
    <div class="quiet">
      <button type="button" class="link" onclick={toggleCode}>{withCode ? 'Use your password' : 'Use an access code'}</button>
      <a href="/privacy">Privacy</a>
    </div>
  </form>
</main>

<style>
  .quiet {
    display: flex;
    justify-content: space-between;
    gap: 12px;
    font-size: calc(13px * var(--ui-scale));
  }
  .quiet .link,
  .quiet a {
    padding: 0;
    border: 0;
    background: none;
    color: var(--slate);
    font: inherit;
    text-decoration: none;
    cursor: pointer;
  }
  .quiet .link:hover,
  .quiet a:hover {
    color: var(--ink);
    text-decoration: underline;
  }
  .code {
    font-family: var(--font-mono, ui-monospace, monospace);
    letter-spacing: 0.02em;
  }
  .passkey {
    justify-content: center;
  }
  .login {
    min-height: 100%;
    display: grid;
    place-items: center;
    padding: 24px 16px;
  }
  form {
    position: relative;
    width: min(340px, 100%);
    display: grid;
    gap: 14px;
    padding-left: 34px;
  }
  /* The form hangs off the same spine as the wire. */
  .wire {
    position: absolute;
    left: 6px;
    top: 4px;
    bottom: 4px;
    width: 10px;
  }
  .wire::before {
    content: '';
    position: absolute;
    left: 4.25px;
    top: 0;
    bottom: 0;
    width: 1.5px;
    background: var(--rule);
  }
  .wire i,
  .wire b {
    position: absolute;
    left: 0;
    width: 10px;
    height: 10px;
    border-radius: 50%;
  }
  .wire i {
    top: 12px;
    background: var(--accent);
  }
  .wire b {
    top: 50%;
    border: 1.5px solid var(--ring);
    background: var(--fog);
  }
  .wire b + b {
    top: auto;
    bottom: 10px;
  }
  h1 {
    margin: 0 0 10px;
    font-family: var(--font-read);
    font-size: calc(34px * var(--ui-scale));
    font-weight: 540;
    font-variation-settings: 'opsz' 72;
    letter-spacing: -0.015em;
  }
  label span {
    display: block;
    margin-bottom: 5px;
    font-size: calc(12.5px * var(--ui-scale));
    font-weight: 560;
  }
  .error {
    margin: 0;
    color: var(--danger);
  }
  .btn {
    height: 38px;
    justify-content: center;
  }
</style>
