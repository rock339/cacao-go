<template>
  <article class="metric-card">
    <div class="metric-top">
      <span class="metric-label">{{ label }}</span>
      <component :is="icon" v-if="icon" class="metric-icon" />
    </div>
    <div class="metric-main">
      <span class="metric-value">{{ value }}</span>
      <span v-if="unit" class="metric-unit">{{ unit }}</span>
    </div>
    <div class="metric-foot">
      <slot>{{ note }}</slot>
    </div>
  </article>
</template>

<script setup>
defineProps({
  label: { type: String, required: true },
  value: { type: [String, Number], default: '—' },
  unit: { type: String, default: '' },
  note: { type: String, default: '' },
  icon: { type: [Object, Function], default: null }
})
</script>
