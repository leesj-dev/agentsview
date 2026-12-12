<!--
  Asks for the daemon's auth token, as the main app does when a request is
  refused with 401. The token is stored the same way (setAuthToken), and the
  page reloads so every read starts again with it.
-->
<script lang="ts">
  import { m } from "../../i18n/index.js";
  import { getAuthToken, setAuthToken } from "../../api/runtime.js";

  let token = $state(getAuthToken());

  function submit(event: SubmitEvent): void {
    event.preventDefault();
    const value = token.trim();
    if (!value) return;
    setAuthToken(value);
    window.location.reload();
  }
</script>

<form class="auth" onsubmit={submit}>
  <h2>{m.app_auth_title()}</h2>
  <p>{m.app_auth_description()}</p>
  <div class="field">
    <input
      type="password"
      autocomplete="off"
      aria-label={m.app_auth_placeholder()}
      placeholder={m.app_auth_placeholder()}
      bind:value={token}
    />
    <button type="submit" disabled={!token.trim()}>{m.app_auth_authenticate()}</button>
  </div>
</form>

<style>
  .auth {
    border-radius: 28px;
    padding: 20px;
    background: var(--am-surface);
    box-shadow: var(--am-card-shadow);
    backdrop-filter: blur(18px) saturate(140%);
    -webkit-backdrop-filter: blur(18px) saturate(140%);
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  h2 {
    margin: 0;
    font-size: 20px;
    font-weight: 500;
    letter-spacing: -0.02em;
  }

  p {
    margin: 0;
    font-size: 13px;
    color: var(--am-muted);
  }

  .field {
    display: flex;
    gap: 8px;
  }

  input {
    flex: 1;
    min-width: 0;
    min-height: 44px;
    box-sizing: border-box;
    padding: 0 14px;
    border: 0;
    border-radius: 14px;
    background: var(--am-inset);
    color: var(--am-ink);
    font: inherit;
    /* 16px keeps iOS from zooming the page on focus. */
    font-size: 16px;
  }

  button {
    flex: none;
    min-height: 44px;
    padding: 0 16px;
    border: 0;
    border-radius: 14px;
    background: var(--am-ink);
    color: var(--am-on-ink);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled {
    opacity: 0.4;
    cursor: default;
  }
</style>
