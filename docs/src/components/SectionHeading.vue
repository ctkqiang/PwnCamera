<script setup lang="ts">
defineProps<{
  index: string
  title: string
  desc?: string
}>()
</script>

<template>
  <div class="section-head">
    <p class="section-eyebrow">{{ index }}</p>
    <h2 class="section-title">{{ title }}</h2>
    <p v-if="desc" class="section-desc">{{ desc }}</p>
  </div>
</template>
