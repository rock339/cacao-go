<template>
  <div class="auth-page">
    <div class="auth-bg" aria-hidden="true"></div>

    <header class="auth-topbar">
      <RouterLink to="/" class="auth-brandline">
        <span class="brand-mark">C</span>
        <span class="brand-copy">
          <span class="brand-name">Cacao</span>
          <span class="brand-caption">{{ $t('app.caption') }}</span>
        </span>
      </RouterLink>
      <LanguageSwitch />
    </header>

    <main class="auth-content">
      <section class="auth-intro" aria-hidden="true">
        <p class="auth-kicker">{{ $t('auth.brandKicker') }}</p>
        <h1>
          {{ $t('auth.brandTitle') }}<br />
          <em>{{ $t('auth.brandEmphasis') }}</em>
        </h1>
        <p class="auth-desc">{{ $t('auth.brandDescription') }}</p>

        <div class="auth-points">
          <div class="auth-point">
            <span class="point-icon"><ApartmentOutlined /></span>
            <div class="point-copy">
              <strong>{{ $t('auth.featureNetwork') }}</strong>
              <span>{{ $t('auth.featureNetworkNote') }}</span>
            </div>
          </div>
          <div class="auth-point">
            <span class="point-icon"><DesktopOutlined /></span>
            <div class="point-copy">
              <strong>{{ $t('auth.featureDevice') }}</strong>
              <span>{{ $t('auth.featureDeviceNote') }}</span>
            </div>
          </div>
          <div class="auth-point">
            <span class="point-icon"><ThunderboltOutlined /></span>
            <div class="point-copy">
              <strong>{{ $t('auth.featureRoute') }}</strong>
              <span>{{ $t('auth.featureRouteNote') }}</span>
            </div>
          </div>
        </div>

        <div class="auth-visual">
          <svg viewBox="0 0 420 150" fill="none" xmlns="http://www.w3.org/2000/svg">
            <path d="M210 78H70" stroke="#c8d7ea" stroke-width="1.2" />
            <path d="M210 78H350" stroke="#c8d7ea" stroke-width="1.2" />
            <path d="M210 78L110 130" stroke="#c8d7ea" stroke-width="1.2" />
            <path d="M210 78L310 130" stroke="#c8d7ea" stroke-width="1.2" />
            <path d="M210 78V24" stroke="#c8d7ea" stroke-width="1.2" />

            <circle cx="210" cy="78" r="21" fill="#ffffff" stroke="#1688f8" stroke-width="1.2" />
            <circle cx="210" cy="78" r="7" fill="#eaf4ff" stroke="#1688f8" />
            <text x="210" y="112" fill="#8a919d" font-size="8" text-anchor="middle" font-family="monospace">CONSOLE</text>

            <g fill="#ffffff" stroke="#d4d8de" stroke-width="1">
              <rect x="36" y="64" width="58" height="28" rx="5" />
              <rect x="326" y="64" width="58" height="28" rx="5" />
              <rect x="76" y="116" width="58" height="28" rx="5" />
              <rect x="286" y="116" width="58" height="28" rx="5" />
              <rect x="181" y="10" width="58" height="28" rx="5" />
            </g>
            <g fill="#5f6672" font-size="7.5" text-anchor="middle" font-family="monospace">
              <text x="65" y="81">NETWORK</text>
              <text x="355" y="81">NETWORK</text>
              <text x="105" y="133">DEVICE</text>
              <text x="315" y="133">DEVICE</text>
              <text x="210" y="27">ROUTE</text>
            </g>
            <g fill="#1688f8">
              <circle cx="122" cy="78" r="2.2" />
              <circle cx="298" cy="78" r="2.2" />
              <circle cx="154" cy="106" r="2.2" />
              <circle cx="266" cy="106" r="2.2" />
              <circle cx="210" cy="47" r="2.2" />
            </g>
          </svg>
        </div>
      </section>

      <section class="auth-card">
        <div class="auth-card-head">
          <p class="auth-kicker">{{ kicker || $t('app.caption') }}</p>
          <h2>{{ title }}</h2>
          <p>{{ subtitle }}</p>
        </div>

        <slot />

        <p class="auth-foot"><slot name="foot" /></p>
      </section>
    </main>
  </div>
</template>

<script setup>
import {
  ApartmentOutlined,
  DesktopOutlined,
  ThunderboltOutlined
} from '@ant-design/icons-vue'
import LanguageSwitch from './LanguageSwitch.vue'

defineProps({
  title: { type: String, required: true },
  subtitle: { type: String, default: '' },
  kicker: { type: String, default: '' }
})
</script>
