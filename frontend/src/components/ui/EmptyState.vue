<template>
  <div class="empty-state">
    <div class="empty-icon"><component :is="icon" /></div>
    <h4>{{ title }}</h4>
    <p v-if="description">{{ description }}</p>
    <div v-if="$slots.default" class="empty-action">
      <slot />
    </div>
  </div>
</template>

<script setup>
import { InboxOutlined } from '@ant-design/icons-vue'

defineProps({
  title: { type: String, required: true },
  description: { type: String, default: '' },
  icon: { type: [Object, Function], default: InboxOutlined }
})
</script>
