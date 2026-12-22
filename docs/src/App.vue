<script setup lang="ts">
import CommandsSection from './components/CommandsSection.vue'
import FaqSection from './components/FaqSection.vue'
import FeatureGrid from './components/FeatureGrid.vue'
import FooterSection from './components/FooterSection.vue'
import HeroSection from './components/HeroSection.vue'
import InstallSection from './components/InstallSection.vue'
import InternalsSection from './components/InternalsSection.vue'
import McpSection from './components/McpSection.vue'
import NavBar from './components/NavBar.vue'
import OutputSection from './components/OutputSection.vue'
import PlatformsSection from './components/PlatformsSection.vue'
import QuickStartSection from './components/QuickStartSection.vue'
import WebSection from './components/WebSection.vue'
</script>

<template>
  <div class="page">
    <NavBar />

    <main>
      <HeroSection />
      <FeatureGrid />
      <InstallSection />
      <QuickStartSection />
      <CommandsSection />
      <McpSection />
      <WebSection />
      <InternalsSection />
      <OutputSection />
      <PlatformsSection />
      <FaqSection />
    </main>

    <FooterSection />
  </div>
</template>
