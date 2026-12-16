<template>
  <div class="min-h-screen bg-background text-foreground flex flex-col lg:flex-row">
    <!-- Left Sidebar (Desktop) / Top Compact Nav (Mobile) -->
    <aside
      class="w-full lg:w-60 lg:shrink-0 border-b lg:border-b-0 lg:border-r border-border bg-card/70 backdrop-blur-sm flex flex-col justify-between"
    >
      <div class="p-4 space-y-4">
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-2.5">
            <div class="h-8 w-8 rounded-xl bg-primary text-primary-foreground flex items-center justify-center font-bold text-sm shadow-sm">
              A
            </div>
            <div>
              <div class="text-sm font-bold tracking-tight">{{ t('agentWorkspace.brandTitle') }}</div>
              <div v-if="appStore.config?.site_name" class="text-[11px] text-muted-foreground truncate max-w-[140px]">
                {{ getLocalizedText(appStore.config?.site_name) }}
              </div>
            </div>
          </div>
          <router-link
            to="/"
            class="lg:hidden inline-flex items-center gap-1 rounded-lg border border-border px-2.5 py-1 text-xs text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft class="h-3.5 w-3.5" />
            <span>{{ t('agentWorkspace.nav.backStore') }}</span>
          </router-link>
        </div>

        <!-- Primary Navigation (Flat 5 first-level items, numeric badge only on batches) -->
        <nav class="flex lg:flex-col gap-1.5 overflow-x-auto pb-1 lg:pb-0">
          <button
            type="button"
            class="flex items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 text-sm font-medium transition-colors shrink-0"
            :class="
              activeTab === 'catalog'
                ? 'bg-primary text-primary-foreground shadow-sm'
                : 'text-muted-foreground hover:bg-secondary hover:text-foreground'
            "
            @click="switchTab('catalog')"
          >
            <span class="inline-flex items-center gap-2.5">
              <ShoppingBag class="h-4 w-4 shrink-0" />
              <span>{{ t('agentWorkspace.nav.catalog') }}</span>
            </span>
          </button>

          <button
            type="button"
            class="flex items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 text-sm font-medium transition-colors shrink-0"
            :class="
              activeTab === 'batches'
                ? 'bg-primary text-primary-foreground shadow-sm'
                : 'text-muted-foreground hover:bg-secondary hover:text-foreground'
            "
            @click="switchTab('batches')"
          >
            <span class="inline-flex items-center gap-2.5">
              <Layers class="h-4 w-4 shrink-0" />
              <span>{{ t('agentWorkspace.nav.batches') }}</span>
            </span>
            <span
              v-if="batchPagination.total > 0"
              class="rounded-full px-2 py-0.5 text-[11px] font-mono font-semibold"
              :class="
                activeTab === 'batches'
                  ? 'bg-primary-foreground/20 text-primary-foreground'
                  : 'bg-secondary text-foreground'
              "
            >
              {{ batchPagination.total }}
            </span>
          </button>

          <button
            type="button"
            class="flex items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 text-sm font-medium transition-colors shrink-0"
            :class="
              activeTab === 'recharge'
                ? 'bg-primary text-primary-foreground shadow-sm'
                : 'text-muted-foreground hover:bg-secondary hover:text-foreground'
            "
            @click="switchTab('recharge')"
          >
            <span class="inline-flex items-center gap-2.5">
              <Wallet class="h-4 w-4 shrink-0" />
              <span>{{ t('agentWorkspace.nav.recharge') }}</span>
            </span>
          </button>

          <button
            type="button"
            class="flex items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 text-sm font-medium transition-colors shrink-0"
            :class="
              activeTab === 'ledger'
                ? 'bg-primary text-primary-foreground shadow-sm'
                : 'text-muted-foreground hover:bg-secondary hover:text-foreground'
            "
            @click="switchTab('ledger')"
          >
            <span class="inline-flex items-center gap-2.5">
              <Receipt class="h-4 w-4 shrink-0" />
              <span>{{ t('agentWorkspace.nav.ledger') }}</span>
            </span>
          </button>

          <button
            type="button"
            class="flex items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 text-sm font-medium transition-colors shrink-0"
            :class="
              activeTab === 'api'
                ? 'bg-primary text-primary-foreground shadow-sm'
                : 'text-muted-foreground hover:bg-secondary hover:text-foreground'
            "
            @click="switchTab('api')"
          >
            <span class="inline-flex items-center gap-2.5">
              <Key class="h-4 w-4 shrink-0" />
              <span>{{ t('agentWorkspace.nav.api') }}</span>
            </span>
          </button>
        </nav>
      </div>

      <div class="hidden lg:block p-4 border-t border-border/60">
        <router-link
          to="/"
          class="flex items-center gap-2 rounded-xl px-3 py-2 text-xs font-medium text-muted-foreground hover:bg-secondary hover:text-foreground transition-colors"
        >
          <ArrowLeft class="h-3.5 w-3.5" />
          <span>{{ t('agentWorkspace.nav.backStore') }}</span>
        </router-link>
      </div>
    </aside>

    <!-- Main Workspace Area -->
    <div class="flex-1 min-w-0 flex flex-col">
      <!-- Top Status Strip -->
      <header class="border-b border-border bg-card/60 backdrop-blur-sm px-4 sm:px-6 py-3.5">
        <div class="max-w-6xl mx-auto flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-4 sm:gap-6">
            <div>
              <div class="text-[11px] text-muted-foreground">{{ t('agentWorkspace.topBar.balanceLabel') }}</div>
              <div class="text-lg sm:text-xl font-bold font-mono tabular-nums">
                ¥{{ overview?.wallet_balance ?? '0.00' }}
              </div>
            </div>

            <div class="h-8 w-px bg-border hidden sm:block" />

            <div>
              <div class="text-[11px] text-muted-foreground flex items-center gap-1">
                <span>{{ t('agentWorkspace.topBar.tierLabel') }}</span>
                <button
                  v-if="overview?.unlocked"
                  type="button"
                  :aria-label="t('agentWorkspace.topBar.tierHelpAria')"
                  class="inline-flex h-4 w-4 items-center justify-center rounded-full border border-border bg-secondary/80 text-[10px] font-bold text-muted-foreground hover:text-foreground transition-colors"
                  @click="showTierModal = true"
                >
                  ?
                </button>
              </div>
              <div class="flex items-center gap-1.5 mt-0.5">
                <span
                  class="inline-flex items-center rounded-lg border px-2.5 py-0.5 text-xs font-bold"
                  :class="currentTierBadgeClass"
                >
                  {{ currentTierLabel }}
                </span>
              </div>
            </div>
          </div>

          <div class="flex items-center gap-2">
            <Button
              v-if="hasAnnouncement"
              type="button"
              variant="outline"
              size="sm"
              class="relative text-xs"
              @click="showAnnouncementModal = true"
            >
              <Bell class="h-3.5 w-3.5 mr-1.5 text-amber-500" />
              <span>{{ t('agentWorkspace.topBar.announcementBtn') }}</span>
              <span
                v-if="announcementUnread"
                class="ml-1.5 h-2 w-2 rounded-full bg-amber-500"
              />
            </Button>

            <Button type="button" size="sm" class="font-bold text-xs" @click="switchTab('recharge')">
              {{ t('agentWorkspace.topBar.rechargeBtn') }}
            </Button>
          </div>
        </div>
      </header>

      <!-- Global Toast Banner -->
      <div v-if="bannerMessage" class="max-w-6xl w-full mx-auto px-4 sm:px-6 pt-4">
        <div
          class="rounded-xl border px-4 py-3 text-xs flex items-center justify-between gap-3"
          :class="
            bannerTone === 'error'
              ? 'border-destructive/30 bg-destructive/10 text-destructive'
              : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
          "
        >
          <span>{{ bannerMessage }}</span>
          <button type="button" class="opacity-70 hover:opacity-100" @click="bannerMessage = ''">✕</button>
        </div>
      </div>

      <!-- Main Body -->
      <main class="flex-1 max-w-6xl w-full mx-auto px-4 sm:px-6 py-6">
        <!-- Loading Skeleton -->
        <div v-if="overviewLoading" class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
          <div v-for="i in 6" :key="i" class="h-36 rounded-2xl border bg-card animate-pulse" />
        </div>

        <!-- Locked State (Zero product or price leakage) -->
        <div
          v-else-if="overview && (!overview.workspace_enabled || !overview.unlocked)"
          class="max-w-xl mx-auto rounded-2xl border bg-card p-6 sm:p-8 space-y-5 shadow-sm"
        >
          <div class="flex items-start gap-3.5">
            <div class="h-10 w-10 rounded-2xl bg-secondary flex items-center justify-center shrink-0">
              <Lock class="h-5 w-5 text-muted-foreground" />
            </div>
            <div class="space-y-1">
              <h1 class="text-base font-bold">{{ t('agentWorkspace.locked.title') }}</h1>
              <p class="text-xs text-muted-foreground leading-relaxed">
                {{
                  !overview.workspace_enabled
                    ? t('agentWorkspace.locked.disabledDesc')
                    : t('agentWorkspace.locked.desc', { threshold: overview.threshold })
                }}
              </p>
            </div>
          </div>

          <div v-if="overview.workspace_enabled" class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
            <div class="rounded-xl border bg-secondary/40 p-3.5 space-y-1">
              <div class="text-muted-foreground">{{ t('agentWorkspace.locked.spentLabel') }}</div>
              <div class="font-mono font-bold text-sm">
                ¥{{ overview.total_spent }} / ¥{{ overview.threshold }}
              </div>
            </div>
            <div class="rounded-xl border bg-secondary/40 p-3.5 space-y-1">
              <div class="text-muted-foreground">{{ t('agentWorkspace.locked.rechargedLabel') }}</div>
              <div class="font-mono font-bold text-sm">
                ¥{{ overview.total_recharged }} / ¥{{ overview.threshold }}
              </div>
            </div>
          </div>

          <div class="flex flex-wrap gap-2.5 pt-1">
            <Button as-child size="sm" class="font-bold">
              <router-link to="/me/api">{{ t('agentWorkspace.locked.goActivateBtn') }}</router-link>
            </Button>
            <Button as-child variant="outline" size="sm">
              <router-link to="/me/wallet">{{ t('agentWorkspace.locked.goWalletBtn') }}</router-link>
            </Button>
          </div>
        </div>

        <!-- Unlocked Tabs -->
        <template v-else-if="overview?.unlocked">
          <!-- TAB 1: 购买卡密 (Clean SKU Grid, Zero Noisy Subtitle / Channel Details) -->
          <section v-if="activeTab === 'catalog'" class="space-y-5">
            <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  v-for="cat in categoryTabs"
                  :key="cat.key"
                  type="button"
                  class="rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors"
                  :class="
                    selectedCategory === cat.key
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-border bg-card text-muted-foreground hover:text-foreground'
                  "
                  @click="selectedCategory = cat.key"
                >
                  {{ cat.label }}
                </button>
              </div>

              <div class="relative w-full sm:w-60">
                <Search class="absolute left-3 top-2.5 h-3.5 w-3.5 text-muted-foreground" />
                <input
                  v-model="catalogKeyword"
                  type="text"
                  :placeholder="t('agentWorkspace.catalog.searchPlaceholder')"
                  class="w-full rounded-xl border border-border bg-card pl-8 pr-3 py-1.5 text-xs focus:outline-none focus:ring-2 focus:ring-ring"
                />
              </div>
            </div>

            <div
              v-if="filteredProducts.length === 0"
              class="rounded-2xl border border-dashed bg-card/50 py-14 text-center text-xs text-muted-foreground"
            >
              {{ t('agentWorkspace.catalog.empty') }}
            </div>

            <div v-else class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3.5">
              <button
                v-for="item in filteredProducts"
                :key="item.sku_id"
                type="button"
                :disabled="!item.in_stock"
                class="group rounded-2xl border bg-card p-4 text-left transition-all flex flex-col justify-between gap-4"
                :class="
                  item.in_stock
                    ? 'hover:border-primary/60 hover:shadow-md cursor-pointer'
                    : 'opacity-55 cursor-not-allowed'
                "
                @click="openBuyModal(item)"
              >
                <div class="flex items-start justify-between gap-2">
                  <div class="font-bold text-sm text-foreground leading-snug">
                    {{ item.display_name }}
                  </div>
                  <span
                    v-if="item.stock_policy === 'show_strict_cap' && item.visible_stock !== null && item.visible_stock !== undefined"
                    class="shrink-0 rounded-md border px-2 py-0.5 font-mono text-[11px]"
                    :class="
                      item.in_stock
                        ? 'border-border bg-secondary/50 text-muted-foreground'
                        : 'border-destructive/30 bg-destructive/10 text-destructive'
                    "
                  >
                    {{
                      item.in_stock
                        ? t('agentWorkspace.catalog.stockLabel', { count: item.visible_stock })
                        : t('agentWorkspace.catalog.soldOut')
                    }}
                  </span>
                </div>

                <div class="flex items-end justify-between gap-2 pt-1 border-t border-border/50">
                  <div>
                    <div class="text-[11px] text-muted-foreground line-through font-mono">
                      {{ t('agentWorkspace.catalog.retailLabel') }} ¥{{ item.retail_price }}
                    </div>
                    <div class="text-xl font-extrabold font-mono text-foreground tracking-tight">
                      ¥{{ item.agent_unit_price }}
                    </div>
                  </div>
                  <span
                    class="rounded-xl px-3 py-1.5 text-xs font-semibold transition-colors"
                    :class="
                      item.in_stock
                        ? 'bg-secondary text-foreground group-hover:bg-primary group-hover:text-primary-foreground'
                        : 'bg-muted text-muted-foreground'
                    "
                  >
                    {{
                      item.in_stock
                        ? t('agentWorkspace.catalog.buyBtn')
                        : t('agentWorkspace.catalog.soldOut')
                    }}
                  </span>
                </div>
              </button>
            </div>
          </section>

          <!-- TAB 2: 我的卡密 / 批次 -->
          <section v-else-if="activeTab === 'batches'" class="space-y-4">
            <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  v-for="flt in batchFilters"
                  :key="flt.key"
                  type="button"
                  class="rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors"
                  :class="
                    batchStatusFilter === flt.key
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-border bg-card text-muted-foreground hover:text-foreground'
                  "
                  @click="changeBatchFilter(flt.key)"
                >
                  {{ flt.label }}
                </button>
              </div>
              <Button variant="outline" size="sm" :disabled="batchesLoading" @click="loadBatches(batchPagination.page)">
                <RefreshCw class="h-3.5 w-3.5 mr-1.5" :class="batchesLoading ? 'animate-spin' : ''" />
                <span>{{ t('orderDetail.fulfillmentStatuses.delivered') ? '刷新' : 'Refresh' }}</span>
              </Button>
            </div>

            <div v-if="batchesLoading" class="space-y-2.5">
              <div v-for="i in 4" :key="i" class="h-20 rounded-2xl border bg-card animate-pulse" />
            </div>
            <div
              v-else-if="filteredBatches.length === 0"
              class="rounded-2xl border border-dashed bg-card/50 py-14 text-center text-xs text-muted-foreground"
            >
              {{ t('agentWorkspace.batches.empty') }}
            </div>
            <div v-else class="space-y-2.5">
              <div
                v-for="row in filteredBatches"
                :key="row.order_no"
                class="rounded-2xl border bg-card p-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"
              >
                <div class="min-w-0 space-y-1">
                  <div class="flex flex-wrap items-center gap-2">
                    <span class="font-bold text-sm">{{ row.display_name }}</span>
                    <span class="rounded-md bg-secondary px-2 py-0.5 font-mono text-xs font-semibold">
                      {{ t('agentWorkspace.batches.qtyUnit', { count: row.quantity }) }}
                    </span>
                    <span
                      class="rounded-full border px-2.5 py-0.5 text-[11px] font-medium"
                      :class="batchStatusBadgeClass(row)"
                    >
                      {{ formatBatchStatusText(row) }}
                    </span>
                  </div>
                  <div class="text-xs text-muted-foreground font-mono flex flex-wrap items-center gap-2">
                    <span>{{ row.order_no }}</span>
                    <span>·</span>
                    <span>¥{{ row.total_amount }} (¥{{ row.unit_price }}/张)</span>
                    <span>·</span>
                    <span>{{ formatTime(row.paid_at || row.created_at) }}</span>
                  </div>
                </div>

                <div class="flex items-center gap-2 shrink-0">
                  <Button
                    v-if="row.delivered_count > 0 || row.status === 'delivered' || row.status === 'completed'"
                    size="sm"
                    class="font-bold text-xs"
                    @click="openBatchDetail(row.order_no)"
                  >
                    <Copy class="h-3.5 w-3.5 mr-1.5" />
                    {{ t('agentWorkspace.batches.viewCardsBtn') }}
                  </Button>
                  <span v-else class="text-xs text-muted-foreground">
                    {{ t('agentWorkspace.batches.processingHint') }}
                  </span>
                </div>
              </div>

              <!-- Pagination -->
              <div
                v-if="batchPagination.total_page > 1"
                class="flex items-center justify-end gap-2 pt-2 text-xs"
              >
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="batchPagination.page <= 1"
                  @click="loadBatches(batchPagination.page - 1)"
                >
                  {{ t('agentWorkspace.pagination.prev') }}
                </Button>
                <span class="text-muted-foreground font-mono">
                  {{
                    t('agentWorkspace.pagination.pageInfo', {
                      page: batchPagination.page,
                      total: batchPagination.total_page,
                    })
                  }}
                </span>
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="batchPagination.page >= batchPagination.total_page"
                  @click="loadBatches(batchPagination.page + 1)"
                >
                  {{ t('agentWorkspace.pagination.next') }}
                </Button>
              </div>
            </div>
          </section>

          <!-- TAB 3: 钱包充值 (Balanced 2-Column Checkout Layout + Recharge History Below) -->
          <section v-else-if="activeTab === 'recharge'" class="space-y-6">
            <div class="grid grid-cols-1 lg:grid-cols-12 gap-5 items-start">
              <!-- Left Column: Amount Presets, Integer Input & Payment Channel Cards -->
              <div class="lg:col-span-7 rounded-2xl border bg-card p-5 sm:p-6 space-y-6 shadow-sm">
                <div>
                  <h2 class="text-base font-bold">{{ t('agentWorkspace.recharge.title') }}</h2>
                  <p class="text-xs text-muted-foreground mt-1">
                    {{ t('agentWorkspace.recharge.subtitle') }}
                  </p>
                </div>

                <div class="space-y-3">
                  <label class="block text-xs font-semibold text-foreground">{{ t('agentWorkspace.recharge.amountLabel') }}</label>
                  <div class="grid grid-cols-3 sm:grid-cols-5 gap-2">
                    <button
                      v-for="preset in ['100', '500', '1000', '2000', '5000']"
                      :key="preset"
                      type="button"
                      class="rounded-xl border py-2.5 font-mono text-xs font-bold transition-all"
                      :class="
                        normalizedRechargeAmount === preset
                          ? 'border-primary bg-primary text-primary-foreground shadow-sm'
                          : 'border-border bg-secondary/40 text-foreground hover:bg-secondary'
                      "
                      @click="setRechargePreset(preset)"
                    >
                      ¥{{ preset }}
                    </button>
                  </div>

                  <div class="relative">
                    <span class="pointer-events-none absolute left-4 top-1/2 -translate-y-1/2 font-mono text-lg font-bold text-muted-foreground">
                      ¥
                    </span>
                    <input
                      :value="rechargeForm.amount"
                      type="text"
                      inputmode="numeric"
                      pattern="[0-9]*"
                      autocomplete="off"
                      :placeholder="t('agentWorkspace.recharge.amountPlaceholder')"
                      class="w-full rounded-xl border bg-background pl-9 pr-14 py-3 font-mono text-lg font-bold tracking-tight focus:outline-none focus:ring-2 focus:ring-ring"
                      :class="
                        normalizedRechargeAmount !== '' && !isRechargeAmountValid
                          ? 'border-destructive/60 focus:ring-destructive/30'
                          : 'border-border'
                      "
                      @input="handleRechargeAmountInput"
                    />
                    <span class="pointer-events-none absolute right-4 top-1/2 -translate-y-1/2 text-xs font-mono font-semibold text-muted-foreground">
                      CNY
                    </span>
                  </div>
                  <p
                    v-if="normalizedRechargeAmount !== '' && !isRechargeAmountValid"
                    class="text-xs font-medium text-destructive"
                  >
                    {{ t('agentWorkspace.recharge.minAmountHint') }}
                  </p>
                </div>

                <div class="space-y-3">
                  <label class="block text-xs font-semibold text-foreground">{{ t('agentWorkspace.recharge.channelLabel') }}</label>
                  <div v-if="channelLoading" class="rounded-xl border border-dashed bg-secondary/30 py-6 text-center text-xs text-muted-foreground">
                    {{ t('agentWorkspace.recharge.channelLoading') }}
                  </div>
                  <div v-else-if="channels.length === 0" class="rounded-xl border border-dashed bg-secondary/30 py-6 text-center text-xs text-muted-foreground">
                    {{ t('agentWorkspace.recharge.noChannels') }}
                  </div>
                  <div v-else class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    <button
                      v-for="ch in channels"
                      :key="ch.id"
                      type="button"
                      class="rounded-xl border p-3.5 text-left transition-all flex items-center justify-between gap-3"
                      :class="
                        rechargeForm.channelId === Number(ch.id)
                          ? 'border-primary bg-primary/5 ring-1 ring-primary/30 shadow-sm'
                          : 'border-border bg-background hover:bg-secondary/40'
                      "
                      @click="rechargeForm.channelId = Number(ch.id)"
                    >
                      <div class="min-w-0 space-y-0.5">
                        <div class="text-xs font-bold text-foreground truncate">{{ ch.name }}</div>
                        <div class="text-[11px] text-muted-foreground truncate">
                          {{
                            String(ch.provider_type || '').toLowerCase() === 'epusdt' || String(ch.name || '').toUpperCase().includes('USDT')
                              ? t('agentWorkspace.recharge.channelTagUsdt')
                              : t('agentWorkspace.recharge.channelTagFiat')
                          }}
                        </div>
                      </div>
                      <span
                        class="flex h-4 w-4 shrink-0 items-center justify-center rounded-full border transition-colors"
                        :class="
                          rechargeForm.channelId === Number(ch.id)
                            ? 'border-primary bg-primary text-primary-foreground'
                            : 'border-muted-foreground/40 bg-transparent'
                        "
                      >
                        <Check v-if="rechargeForm.channelId === Number(ch.id)" class="h-2.5 w-2.5" />
                      </span>
                    </button>
                  </div>
                </div>
              </div>

              <!-- Right Column: Real-Time Settlement Summary Card -->
              <div class="lg:col-span-5 rounded-2xl border bg-card p-5 sm:p-6 space-y-5 shadow-sm">
                <div class="flex items-center justify-between border-b border-border/60 pb-3.5">
                  <h3 class="text-sm font-bold text-foreground">{{ t('agentWorkspace.recharge.summaryTitle') }}</h3>
                  <span class="rounded-full bg-secondary px-2.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                    CNY
                  </span>
                </div>

                <div class="space-y-3 text-xs">
                  <div class="flex items-center justify-between">
                    <span class="text-muted-foreground">{{ t('agentWorkspace.recharge.summaryCurrentBalance') }}</span>
                    <span class="font-mono font-semibold text-foreground">¥{{ overview?.wallet_balance ?? '0.00' }}</span>
                  </div>
                  <div class="flex items-center justify-between">
                    <span class="text-muted-foreground">{{ t('agentWorkspace.recharge.summaryPrincipal') }}</span>
                    <span class="font-mono font-bold text-foreground">¥{{ rechargePrincipalDisplay }}</span>
                  </div>
                  <div class="flex items-center justify-between gap-2">
                    <span class="text-muted-foreground shrink-0">{{ t('agentWorkspace.recharge.summaryChannel') }}</span>
                    <span class="font-semibold text-foreground truncate">
                      {{ selectedRechargeChannel?.name || t('agentWorkspace.recharge.summaryChannelUnselected') }}
                    </span>
                  </div>
                  <div class="flex items-center justify-between">
                    <span class="text-muted-foreground">{{ t('agentWorkspace.recharge.summaryFee') }}</span>
                    <span class="font-mono" :class="selectedChannelFeeCents > 0 ? 'text-amber-600 dark:text-amber-400 font-semibold' : 'text-muted-foreground'">
                      {{ selectedChannelFeeDisplay || t('agentWorkspace.recharge.summaryFeeFree') }}
                    </span>
                  </div>
                </div>

                <div class="rounded-xl bg-secondary/50 p-4 flex items-baseline justify-between gap-2">
                  <span class="text-xs font-semibold text-muted-foreground">{{ t('agentWorkspace.recharge.summaryPayable') }}</span>
                  <span class="font-mono text-2xl font-extrabold tracking-tight text-foreground">
                    ¥{{ rechargePayableDisplay }}
                  </span>
                </div>

                <Button
                  type="button"
                  class="h-11 w-full font-bold text-sm"
                  :disabled="recharging || !isRechargeAmountValid || rechargeForm.channelId <= 0"
                  @click="submitRecharge"
                >
                  {{
                    recharging
                      ? t('agentWorkspace.recharge.submittingBtn')
                      : t('agentWorkspace.recharge.submitBtn')
                  }}
                </Button>

                <p class="text-[11px] leading-relaxed text-muted-foreground">
                  {{ t('agentWorkspace.recharge.nonWithdrawableNotice') }}
                </p>
              </div>
            </div>

            <!-- Recharge History Table -->
            <div class="rounded-2xl border bg-card overflow-hidden">
              <div class="px-5 py-3.5 border-b flex items-center justify-between">
                <h3 class="text-sm font-bold">{{ t('agentWorkspace.recharge.historyTitle') }}</h3>
                <Button variant="ghost" size="sm" :disabled="rechargeListLoading" @click="loadRecharges(rechargePagination.page)">
                  <RefreshCw class="h-3.5 w-3.5" :class="rechargeListLoading ? 'animate-spin' : ''" />
                </Button>
              </div>
              <div
                v-if="!rechargeListLoading && rechargeRows.length === 0"
                class="py-10 text-center text-xs text-muted-foreground"
              >
                {{ t('agentWorkspace.recharge.historyEmpty') }}
              </div>
              <div v-else class="overflow-x-auto">
                <table class="w-full text-xs">
                  <thead class="border-b bg-secondary/40 text-left text-muted-foreground">
                    <tr>
                      <th class="p-3">{{ t('agentWorkspace.recharge.colNo') }}</th>
                      <th class="p-3">{{ t('agentWorkspace.recharge.colAmount') }}</th>
                      <th class="p-3">{{ t('agentWorkspace.recharge.colPayable') }}</th>
                      <th class="p-3">{{ t('agentWorkspace.recharge.colStatus') }}</th>
                      <th class="p-3">{{ t('agentWorkspace.recharge.colTime') }}</th>
                    </tr>
                  </thead>
                  <tbody class="divide-y">
                    <tr v-for="r in rechargeRows" :key="r.recharge_no">
                      <td class="p-3 font-mono">
                        <router-link
                          :to="`/recharge-orders/${encodeURIComponent(r.recharge_no)}`"
                          class="text-primary hover:underline"
                        >
                          {{ r.recharge_no }}
                        </router-link>
                      </td>
                      <td class="p-3 font-mono font-bold">¥{{ r.amount }}</td>
                      <td class="p-3 font-mono">¥{{ r.payable_amount }}</td>
                      <td class="p-3">
                        <span
                          class="rounded-full px-2 py-0.5 text-[11px]"
                          :class="
                            r.status === 'success' || r.status === 'paid'
                              ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                              : 'bg-secondary text-muted-foreground'
                          "
                        >
                          {{
                            r.status === 'success' || r.status === 'paid'
                              ? t('agentWorkspace.recharge.statusSuccess')
                              : r.status === 'pending'
                                ? t('agentWorkspace.recharge.statusPending')
                                : t('agentWorkspace.recharge.statusFailed')
                          }}
                        </span>
                      </td>
                      <td class="p-3 text-muted-foreground font-mono">
                        {{ formatTime(r.paid_at || r.created_at) }}
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
              <div
                v-if="rechargePagination.total_page > 1"
                class="flex items-center justify-end gap-2 px-4 py-3 border-t text-xs"
              >
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="rechargePagination.page <= 1 || rechargeListLoading"
                  @click="loadRecharges(rechargePagination.page - 1)"
                >
                  {{ t('agentWorkspace.pagination.prev') }}
                </Button>
                <span class="text-muted-foreground font-mono">
                  {{
                    t('agentWorkspace.pagination.pageInfo', {
                      page: rechargePagination.page,
                      total: rechargePagination.total_page,
                    })
                  }}
                </span>
                <Button
                  variant="outline"
                  size="sm"
                  :disabled="rechargePagination.page >= rechargePagination.total_page || rechargeListLoading"
                  @click="loadRecharges(rechargePagination.page + 1)"
                >
                  {{ t('agentWorkspace.pagination.next') }}
                </Button>
              </div>
            </div>
          </section>

          <!-- TAB 4: 资金流水 -->
          <section v-else-if="activeTab === 'ledger'" class="rounded-2xl border bg-card overflow-hidden">
            <div class="px-5 py-3.5 border-b flex items-center justify-between">
              <h2 class="text-sm font-bold">{{ t('agentWorkspace.ledger.title') }}</h2>
              <Button variant="ghost" size="sm" :disabled="txnLoading" @click="loadTransactions(txnPagination.page)">
                <RefreshCw class="h-3.5 w-3.5" :class="txnLoading ? 'animate-spin' : ''" />
              </Button>
            </div>
            <div v-if="!txnLoading && txnRows.length === 0" class="py-12 text-center text-xs text-muted-foreground">
              {{ t('agentWorkspace.ledger.empty') }}
            </div>
            <div v-else class="overflow-x-auto">
              <table class="w-full text-xs">
                <thead class="border-b bg-secondary/40 text-left text-muted-foreground">
                  <tr>
                    <th class="p-3">{{ t('agentWorkspace.ledger.colTime') }}</th>
                    <th class="p-3">{{ t('agentWorkspace.ledger.colDirection') }}</th>
                    <th class="p-3">{{ t('agentWorkspace.ledger.colAmount') }}</th>
                    <th class="p-3">{{ t('agentWorkspace.ledger.colAfter') }}</th>
                    <th class="p-3">{{ t('agentWorkspace.ledger.colRemark') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y">
                  <tr v-for="tx in txnRows" :key="tx.id">
                    <td class="p-3 font-mono text-muted-foreground">{{ formatTime(tx.created_at) }}</td>
                    <td class="p-3">
                      <span
                        class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                        :class="
                          tx.direction === 'in'
                            ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                            : 'bg-secondary text-foreground'
                        "
                      >
                        {{
                          tx.direction === 'in'
                            ? t('agentWorkspace.ledger.dirIn')
                            : t('agentWorkspace.ledger.dirOut')
                        }}
                      </span>
                    </td>
                    <td
                      class="p-3 font-mono font-bold"
                      :class="tx.direction === 'in' ? 'text-emerald-600 dark:text-emerald-400' : ''"
                    >
                      {{ tx.direction === 'in' ? '+' : '-' }}¥{{ tx.amount }}
                    </td>
                    <td class="p-3 font-mono">¥{{ tx.balance_after }}</td>
                    <td class="p-3 text-muted-foreground font-mono">
                      {{ tx.reference || tx.remark || tx.type }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div
              v-if="txnPagination.total_page > 1"
              class="flex items-center justify-end gap-2 px-4 py-3 border-t text-xs"
            >
              <Button
                variant="outline"
                size="sm"
                :disabled="txnPagination.page <= 1 || txnLoading"
                @click="loadTransactions(txnPagination.page - 1)"
              >
                {{ t('agentWorkspace.pagination.prev') }}
              </Button>
              <span class="text-muted-foreground font-mono">
                {{
                  t('agentWorkspace.pagination.pageInfo', {
                    page: txnPagination.page,
                    total: txnPagination.total_page,
                  })
                }}
              </span>
              <Button
                variant="outline"
                size="sm"
                :disabled="txnPagination.page >= txnPagination.total_page || txnLoading"
                @click="loadTransactions(txnPagination.page + 1)"
              >
                {{ t('agentWorkspace.pagination.next') }}
              </Button>
            </div>
          </section>

          <!-- TAB 5: API 接入 (Reuses ApiPanel with real-time sync notice) -->
          <section v-else-if="activeTab === 'api'" class="space-y-4">
            <div class="rounded-2xl border border-primary/20 bg-primary/5 px-4 py-3 text-xs text-foreground flex items-center gap-2.5">
              <Info class="h-4 w-4 text-primary shrink-0" />
              <span>{{ t('agentWorkspace.apiSyncNotice') }}</span>
            </div>
            <ApiPanel :embedded-in-agent="true" />
          </section>
        </template>
      </main>
    </div>

    <!-- MODAL 1: Quick Buy SKU Modal -->
    <Teleport to="body">
      <div
        v-if="showBuyModal && selectedSku"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 backdrop-blur-sm p-4"
        @click.self="showBuyModal = false"
      >
        <div class="w-full max-w-md rounded-2xl border bg-card p-6 shadow-2xl space-y-5">
          <div class="flex items-start justify-between gap-3">
            <div>
              <div class="text-xs text-muted-foreground">{{ t('agentWorkspace.buyModal.title') }}</div>
              <h3 class="text-base font-bold mt-0.5">{{ selectedSku.display_name }}</h3>
            </div>
            <button type="button" class="text-muted-foreground hover:text-foreground" @click="showBuyModal = false">
              ✕
            </button>
          </div>

          <div class="rounded-xl bg-secondary/50 p-3.5 flex items-center justify-between text-xs">
            <span class="text-muted-foreground">{{ t('agentWorkspace.buyModal.unitPriceLabel') }}</span>
            <span class="font-mono text-base font-extrabold">¥{{ selectedSku.agent_unit_price }}</span>
          </div>

          <div class="space-y-2.5">
            <div class="flex items-center justify-between text-xs">
              <span class="font-semibold">{{ t('agentWorkspace.buyModal.quantityLabel') }}</span>
              <span
                v-if="selectedSku.stock_policy === 'show_strict_cap' && selectedSku.visible_stock"
                class="text-muted-foreground font-mono"
              >
                {{ t('agentWorkspace.buyModal.stockCapHint', { max: selectedSkuMaxQty }) }}
              </span>
            </div>
            <div class="grid grid-cols-5 gap-1.5">
              <button
                v-for="q in [1, 5, 10, 20, 50]"
                :key="q"
                type="button"
                :disabled="q > selectedSkuMaxQty"
                class="rounded-xl border py-2 font-mono text-xs font-bold transition-colors disabled:opacity-35"
                :class="
                  buyQuantity === q
                    ? 'border-primary bg-primary text-primary-foreground'
                    : 'border-border bg-background hover:bg-secondary'
                "
                @click="buyQuantity = q"
              >
                {{ q }}
              </button>
            </div>
            <input
              v-model.number="buyQuantity"
              type="number"
              min="1"
              :max="selectedSkuMaxQty"
              class="w-full rounded-xl border border-border bg-background px-3.5 py-2 font-mono text-sm focus:outline-none focus:ring-2 focus:ring-ring"
            />
          </div>

          <div class="rounded-xl border p-3.5 space-y-1.5 text-xs">
            <div class="flex items-center justify-between">
              <span class="text-muted-foreground">{{ t('agentWorkspace.buyModal.totalLabel') }}</span>
              <span class="font-mono text-lg font-extrabold">¥{{ buyTotalAmountText }}</span>
            </div>
            <div class="flex items-center justify-between text-[11px]">
              <span class="text-muted-foreground">
                {{ t('agentWorkspace.buyModal.balanceAfterLabel', { balance: overview?.wallet_balance ?? '0.00' }) }}
              </span>
              <span v-if="buyShortageText" class="text-destructive font-semibold font-mono">
                {{ t('agentWorkspace.buyModal.insufficientBalance', { shortage: buyShortageText }) }}
              </span>
            </div>
          </div>

          <p class="text-[11px] text-muted-foreground">
            {{ t('agentWorkspace.buyModal.nonWithdrawableHint') }}
          </p>

          <div class="flex justify-end gap-2.5">
            <Button
              v-if="buyShortageText"
              type="button"
              variant="default"
              class="w-full font-bold"
              @click="jumpToRechargeFromModal"
            >
              {{ t('agentWorkspace.buyModal.goRechargeBtn') }}
            </Button>
            <Button
              v-else
              type="button"
              class="w-full font-bold"
              :disabled="buyingOrder || normalizedBuyQty <= 0"
              @click="submitAgentOrder"
            >
              {{
                buyingOrder
                  ? t('agentWorkspace.buyModal.submittingBtn')
                  : t('agentWorkspace.buyModal.confirmBtn')
              }}
            </Button>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- MODAL 2: Batch Card Extraction & Dual-Copy / Local Activation Check -->
    <Teleport to="body">
      <div
        v-if="showBatchDrawer && activeBatch"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 backdrop-blur-sm p-4"
        @click.self="showBatchDrawer = false"
      >
        <div class="w-full max-w-2xl rounded-2xl border bg-card p-6 shadow-2xl space-y-4 max-h-[88vh] flex flex-col">
          <div class="flex items-start justify-between gap-3">
            <div>
              <div class="text-xs text-muted-foreground font-mono">{{ activeBatch.order_no }}</div>
              <h3 class="text-base font-bold mt-0.5">
                {{ activeBatch.display_name }} ·
                {{ t('agentWorkspace.batches.qtyUnit', { count: activeBatchCodes.length || activeBatch.quantity }) }}
              </h3>
            </div>
            <button type="button" class="text-muted-foreground hover:text-foreground" @click="showBatchDrawer = false">
              ✕
            </button>
          </div>

          <!-- Dual Copy & Export Bar -->
          <div class="flex flex-wrap items-center gap-2">
            <Button size="sm" class="font-bold text-xs" @click="handleCopyPureCards">
              <Copy class="h-3.5 w-3.5 mr-1.5" />
              {{ t('agentWorkspace.batches.copyPureBtn') }}
            </Button>
            <Button
              v-if="activeBatch.redemption_url"
              size="sm"
              variant="secondary"
              class="font-semibold text-xs"
              @click="handleCopyCardsWithUrl"
            >
              <Copy class="h-3.5 w-3.5 mr-1.5" />
              {{ t('agentWorkspace.batches.copyWithUrlBtn') }}
            </Button>
            <Button size="sm" variant="outline" class="text-xs" @click="handleExportPureTxt">
              <Download class="h-3.5 w-3.5 mr-1.5" />
              {{ t('agentWorkspace.batches.exportPureTxtBtn') }}
            </Button>
            <Button
              v-if="overview?.status_lookup_enabled !== false && Boolean(activeBatch.redemption_url) && activeBatchCodes.length > 0 && activeBatchCodes.length <= 200"
              size="sm"
              variant="outline"
              class="text-xs ml-auto"
              :disabled="checkingBatchStatus"
              @click="handleCheckBatchStatus"
            >
              <RefreshCw class="h-3.5 w-3.5 mr-1.5" :class="checkingBatchStatus ? 'animate-spin' : ''" />
              {{
                checkingBatchStatus
                  ? t('agentWorkspace.batches.checkingStatusBtn')
                  : t('agentWorkspace.batches.checkStatusBtn')
              }}
            </Button>
          </div>

          <div v-if="activeBatch.redemption_url" class="text-[11px] text-muted-foreground font-mono">
            {{ t('agentWorkspace.batches.activationUrlLabel') }}: {{ activeBatch.redemption_url }}
          </div>

          <div class="flex-1 overflow-y-auto rounded-xl border bg-secondary/30 divide-y font-mono text-xs">
            <div
              v-for="(code, idx) in activeBatchCodes"
              :key="`${idx}-${code}`"
              class="px-3.5 py-2 flex items-center justify-between gap-3"
            >
              <span class="break-all select-all">{{ code }}</span>
              <span
                v-if="cdkStatusMap[code]"
                class="shrink-0 rounded-full px-2 py-0.5 text-[10px] font-sans font-semibold"
                :class="cdkStatusBadgeClass(cdkStatusMap[code]!.status)"
              >
                {{ formatCdkStatusLabel(cdkStatusMap[code]!) }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- MODAL 3: 4-Tier Threshold Progress Modal (Zero hardcoded product prices) -->
    <Teleport to="body">
      <div
        v-if="showTierModal && overview"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 backdrop-blur-sm p-4"
        @click.self="showTierModal = false"
      >
        <div class="w-full max-w-lg rounded-2xl border bg-card p-6 shadow-2xl space-y-5">
          <div class="flex items-start justify-between gap-3">
            <div>
              <h3 class="text-base font-bold">{{ t('agentWorkspace.tierModal.title') }}</h3>
              <p class="text-xs text-muted-foreground mt-1 leading-relaxed">
                {{ t('agentWorkspace.tierModal.desc') }}
              </p>
            </div>
            <button type="button" class="text-muted-foreground hover:text-foreground" @click="showTierModal = false">
              ✕
            </button>
          </div>

          <div class="rounded-xl bg-secondary/50 p-3.5 space-y-2 text-xs">
            <div class="font-mono font-semibold">
              {{
                t('agentWorkspace.tierModal.currentMetrics', {
                  spent: overview.total_spent,
                  recharged: overview.total_recharged,
                })
              }}
            </div>
            <div class="h-2 w-full rounded-full bg-background overflow-hidden">
              <div
                class="h-full rounded-full bg-primary transition-all duration-500"
                :style="{ width: `${Math.min(100, Math.max(6, overview.next_tier_progress_pct || 0))}%` }"
              />
            </div>
            <div class="text-[11px] text-muted-foreground">
              <template v-if="overview.next_tier_name && overview.next_tier_remaining">
                {{
                  t('agentWorkspace.tierModal.nextTierHint', {
                    tier: getLocalizedText(overview.next_tier_name),
                    remaining: overview.next_tier_remaining,
                    pct: overview.next_tier_progress_pct,
                  })
                }}
              </template>
              <template v-else>
                {{ t('agentWorkspace.tierModal.maxTierHint') }}
              </template>
            </div>
          </div>

          <div class="space-y-2.5">
            <div
              v-for="step in overview.tier_steps"
              :key="step.id"
              class="rounded-xl border p-3.5 flex items-center justify-between gap-3 text-xs"
              :class="step.is_current ? 'border-primary bg-primary/5' : 'border-border bg-background'"
            >
              <div class="space-y-0.5">
                <div class="font-bold text-sm flex items-center gap-2">
                  <span>{{ getLocalizedText(step.name) }}</span>
                  <span
                    v-if="step.is_current"
                    class="rounded-full bg-primary text-primary-foreground px-2 py-0.5 text-[10px]"
                  >
                    {{ t('agentWorkspace.tierModal.currentBadge') }}
                  </span>
                </div>
                <div class="text-muted-foreground font-mono text-[11px]">
                  {{
                    t('agentWorkspace.tierModal.thresholdMeta', {
                      spend: step.spend_threshold,
                      recharge: step.recharge_threshold,
                    })
                  }}
                </div>
              </div>
              <span
                v-if="step.reached"
                class="rounded-full bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 px-2.5 py-0.5 text-[11px] font-semibold shrink-0"
              >
                {{ t('agentWorkspace.tierModal.reached') }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- MODAL 4: Sanitized Markdown Announcement Modal (Mute Today / Don't Show Again) -->
    <Teleport to="body">
      <div
        v-if="showAnnouncementModal && hasAnnouncement"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 backdrop-blur-sm p-4"
        @click.self="showAnnouncementModal = false"
      >
        <div class="w-full max-w-lg rounded-2xl border bg-card p-6 shadow-2xl space-y-4">
          <div class="flex items-start justify-between gap-3">
            <div class="flex items-center gap-2">
              <Bell class="h-4 w-4 text-amber-500 shrink-0" />
              <h3 class="text-base font-bold">
                {{ overview?.announcement?.title || t('agentWorkspace.announcement.titleFallback') }}
              </h3>
            </div>
            <button
              type="button"
              class="text-muted-foreground hover:text-foreground"
              @click="showAnnouncementModal = false"
            >
              ✕
            </button>
          </div>

          <div
            class="rounded-xl border bg-secondary/30 p-4 prose prose-sm dark:prose-invert max-w-none text-xs leading-relaxed max-h-[55vh] overflow-y-auto"
            v-html="sanitizedAnnouncementHtml"
          />

          <div class="flex flex-wrap items-center justify-end gap-2 pt-1">
            <Button type="button" variant="ghost" size="sm" class="text-xs" @click="muteAnnouncementToday">
              {{ t('agentWorkspace.announcement.muteTodayBtn') }}
            </Button>
            <Button type="button" variant="outline" size="sm" class="text-xs" @click="muteAnnouncementForever">
              {{ t('agentWorkspace.announcement.muteForeverBtn') }}
            </Button>
            <Button type="button" size="sm" class="font-bold text-xs" @click="showAnnouncementModal = false">
              {{ t('agentWorkspace.announcement.closeBtn') }}
            </Button>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  ArrowLeft,
  Bell,
  Check,
  Copy,
  Download,
  Info,
  Key,
  Layers,
  Lock,
  Receipt,
  RefreshCw,
  Search,
  ShoppingBag,
  Wallet,
} from 'lucide-vue-next'
import DOMPurify from 'dompurify'
import { Button } from '@/components/ui/button'
import { walletAPI } from '../api'
import { useAppStore } from '../stores/app'
import { copyText } from '../utils/clipboard'
import { amountToCents, calculateFeeCents, centsToAmount, rateToBasisPoints } from '../utils/money'
import ApiPanel from '../views/personal/ApiPanel.vue'
import {
  agentWorkspaceAPI,
  type AgentWorkspaceBatchSummary,
  type AgentWorkspaceCDKStatusItem,
  type AgentWorkspaceOverview,
  type AgentWorkspaceRechargeRow,
  type AgentWorkspaceSKUItem,
  type AgentWorkspaceTxnRow,
} from './api'
import {
  ANNOUNCEMENT_MUTE_TODAY_KEY,
  ANNOUNCEMENT_MUTE_VERSION_KEY,
  formatCardWithRedemptionList,
  formatPureCardList,
  renderSafeMarkdown,
  shouldAutoOpenAnnouncement,
} from './safeMarkdown'

type WorkspaceTab = 'catalog' | 'batches' | 'recharge' | 'ledger' | 'api'

const { t, locale } = useI18n()
const router = useRouter()
const appStore = useAppStore()

const activeTab = ref<WorkspaceTab>('catalog')
const bannerMessage = ref('')
const bannerTone = ref<'success' | 'error'>('success')

const showBanner = (msg: string, tone: 'success' | 'error' = 'success') => {
  bannerMessage.value = msg
  bannerTone.value = tone
}

const getLocalizedText = (map?: Record<string, string> | string | null): string => {
  if (!map) return ''
  if (typeof map === 'string') return map
  const loc = String(locale.value || 'zh-CN')
  return map[loc] || map['zh-CN'] || map['zh-TW'] || map['en-US'] || Object.values(map).find(Boolean) || ''
}

const formatTime = (iso?: string) => {
  if (!iso) return '-'
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString()
}

const todayDateKey = () => {
  const now = new Date()
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const day = String(now.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

// ==================== 1. Overview & Announcement ====================
const overviewLoading = ref(true)
const overview = ref<AgentWorkspaceOverview | null>(null)
const showTierModal = ref(false)
const showAnnouncementModal = ref(false)
const mutedDateRef = ref<string | null>(localStorage.getItem(ANNOUNCEMENT_MUTE_TODAY_KEY))
const mutedVersionRef = ref<string | null>(localStorage.getItem(ANNOUNCEMENT_MUTE_VERSION_KEY))

const hasAnnouncement = computed(() =>
  Boolean(overview.value?.announcement?.enabled && overview.value?.announcement?.markdown?.trim()),
)

const announcementUnread = computed(() =>
  shouldAutoOpenAnnouncement(
    overview.value?.announcement,
    todayDateKey(),
    mutedDateRef.value,
    mutedVersionRef.value,
  ),
)

const sanitizedAnnouncementHtml = computed(() =>
  renderSafeMarkdown(overview.value?.announcement?.markdown || '', (html) =>
    DOMPurify.sanitize(html, {
      ALLOWED_TAGS: ['h2', 'h3', 'h4', 'p', 'ul', 'li', 'pre', 'code', 'strong', 'em', 'a', 'br'],
      ALLOWED_ATTR: ['href', 'target', 'rel'],
      FORBID_TAGS: ['script', 'iframe', 'object', 'embed', 'form', 'style', 'svg', 'math'],
      FORBID_ATTR: ['onerror', 'onload', 'onclick', 'onmouseover', 'style'],
    }),
  ),
)

const muteAnnouncementToday = () => {
  const today = todayDateKey()
  localStorage.setItem(ANNOUNCEMENT_MUTE_TODAY_KEY, today)
  mutedDateRef.value = today
  showAnnouncementModal.value = false
}

const muteAnnouncementForever = () => {
  const ver = String(overview.value?.announcement?.version ?? '1')
  localStorage.setItem(ANNOUNCEMENT_MUTE_VERSION_KEY, ver)
  mutedVersionRef.value = ver
  showAnnouncementModal.value = false
}

const currentTierLabel = computed(() => {
  const name = getLocalizedText(overview.value?.current_tier?.name)
  return name || t('agentWorkspace.topBar.tierUnmatched')
})

const currentTierBadgeClass = computed(() => {
  const current = overview.value?.current_tier || overview.value?.tier_steps?.find((s) => s.is_current)
  const slug = current?.slug || ''
  if (slug.includes('black') || (current?.sort_order ?? 0) >= 40) {
    return 'border-foreground bg-foreground text-background'
  }
  if (slug.includes('diamond') || (current?.sort_order ?? 0) >= 30) {
    return 'border-sky-500/40 bg-sky-500/10 text-sky-700 dark:text-sky-300'
  }
  if (slug.includes('advanced') || (current?.sort_order ?? 0) >= 20) {
    return 'border-indigo-500/40 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300'
  }
  return 'border-border bg-secondary text-foreground'
})

const loadOverview = async (autoCheckNotice = false) => {
  overviewLoading.value = !overview.value
  try {
    const res = await agentWorkspaceAPI.getOverview()
    overview.value = res.data?.data || null
    if (autoCheckNotice && overview.value?.unlocked && announcementUnread.value) {
      showAnnouncementModal.value = true
    }
  } catch (err: any) {
    showBanner(err?.message || 'Failed to load workspace', 'error')
  } finally {
    overviewLoading.value = false
  }
}

// ==================== 2. Catalog Filtering & Quick Buy ====================
const selectedCategory = ref<'all' | 'gpt' | 'claude' | 'gemini'>('all')
const catalogKeyword = ref('')

const detectBrandCategory = (name: string): 'gpt' | 'claude' | 'gemini' | 'other' => {
  const lower = name.toLowerCase()
  if (lower.includes('gpt') || lower.includes('openai') || lower.includes('plus') || lower.includes('codex')) {
    return 'gpt'
  }
  if (lower.includes('claude') || lower.includes('anthropic')) {
    return 'claude'
  }
  if (lower.includes('gemini')) {
    return 'gemini'
  }
  return 'other'
}

const categoryTabs = computed(() => {
  const list = overview.value?.products || []
  const tabs: Array<{ key: 'all' | 'gpt' | 'claude' | 'gemini'; label: string }> = [
    { key: 'all', label: t('agentWorkspace.catalog.filterAll') },
  ]
  if (list.some((p) => detectBrandCategory(p.display_name) === 'gpt')) {
    tabs.push({ key: 'gpt', label: 'ChatGPT' })
  }
  if (list.some((p) => detectBrandCategory(p.display_name) === 'claude')) {
    tabs.push({ key: 'claude', label: 'Claude' })
  }
  if (list.some((p) => detectBrandCategory(p.display_name) === 'gemini')) {
    tabs.push({ key: 'gemini', label: 'Gemini' })
  }
  return tabs
})

const filteredProducts = computed(() => {
  let list = overview.value?.products || []
  if (selectedCategory.value !== 'all') {
    list = list.filter((p) => detectBrandCategory(p.display_name) === selectedCategory.value)
  }
  const kw = catalogKeyword.value.trim().toLowerCase()
  if (kw) {
    list = list.filter((p) => p.display_name.toLowerCase().includes(kw))
  }
  return list
})

const showBuyModal = ref(false)
const selectedSku = ref<AgentWorkspaceSKUItem | null>(null)
const buyQuantity = ref(1)
const buyIdempotencyKey = ref('')
const buyingOrder = ref(false)

const generateIdempotencyKey = () => {
  const rand = Math.random().toString(36).slice(2, 10)
  return `agw_${Date.now()}_${rand}`
}

const selectedSkuMaxQty = computed(() => {
  const sku = selectedSku.value
  if (!sku) return 200
  if (sku.stock_policy === 'show_strict_cap' && typeof sku.visible_stock === 'number' && sku.visible_stock > 0) {
    return Math.min(200, sku.visible_stock)
  }
  return 200
})

const normalizedBuyQty = computed(() => {
  const n = Math.floor(Number(buyQuantity.value) || 0)
  if (n <= 0) return 0
  return Math.min(n, selectedSkuMaxQty.value)
})

const buyTotalCents = computed(() => {
  const unitCents = amountToCents(selectedSku.value?.agent_unit_price || '0') || 0
  return unitCents * normalizedBuyQty.value
})

const buyTotalAmountText = computed(() => centsToAmount(buyTotalCents.value))

const buyShortageText = computed(() => {
  const balCents = amountToCents(overview.value?.wallet_balance || '0') || 0
  if (buyTotalCents.value <= balCents) return ''
  return centsToAmount(buyTotalCents.value - balCents)
})

const openBuyModal = (item: AgentWorkspaceSKUItem) => {
  if (!item.in_stock) return
  selectedSku.value = item
  buyQuantity.value = 1
  buyIdempotencyKey.value = generateIdempotencyKey()
  showBuyModal.value = true
}

const jumpToRechargeFromModal = () => {
  if (buyShortageText.value) {
    rechargeForm.amount = String(Math.max(100, Math.ceil(Number(buyShortageText.value))))
  }
  showBuyModal.value = false
  switchTab('recharge')
}

const submitAgentOrder = async () => {
  if (!selectedSku.value || normalizedBuyQty.value <= 0) return
  buyingOrder.value = true
  try {
    const res = await agentWorkspaceAPI.createOrder({
      sku_id: selectedSku.value.sku_id,
      quantity: normalizedBuyQty.value,
      idempotency_key: buyIdempotencyKey.value,
    })
    const created = res.data?.data
    showBuyModal.value = false
    await Promise.all([loadOverview(false), loadBatches(1)])

    if (created?.pure_codes?.length > 0) {
      activeBatch.value = {
        order_id: created.order_id,
        order_no: created.order_no,
        sku_id: selectedSku.value.sku_id,
        display_name: created.display_name || selectedSku.value.display_name,
        quantity: created.quantity,
        unit_price: created.unit_price,
        total_amount: created.total_amount,
        currency: created.currency,
        status: created.status,
        status_text: created.status_text || '',
        redemption_url: created.redemption_url || selectedSku.value.redemption_url || '',
        delivered_count: created.pure_codes.length,
        pure_codes: created.pure_codes,
        created_at: new Date().toISOString(),
      }
      cdkStatusMap.value = {}
      showBatchDrawer.value = true
    } else {
      activeTab.value = 'batches'
      showBanner(t('agentWorkspace.batches.statusProcessing'), 'success')
    }
  } catch (err: any) {
    buyIdempotencyKey.value = generateIdempotencyKey()
    showBanner(err?.message || 'Order failed', 'error')
  } finally {
    buyingOrder.value = false
  }
}

// ==================== 3. Batches & Card Extraction / Local Activation Status ====================
const batchesLoading = ref(false)
const batches = ref<AgentWorkspaceBatchSummary[]>([])
const batchStatusFilter = ref<'all' | 'delivered' | 'processing'>('all')
const batchPagination = ref({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const batchFilters = computed(() => [
  { key: 'all' as const, label: t('agentWorkspace.batches.filterAll') },
  { key: 'delivered' as const, label: t('agentWorkspace.batches.filterDelivered') },
  { key: 'processing' as const, label: t('agentWorkspace.batches.filterProcessing') },
])

const formatBatchStatusText = (row: AgentWorkspaceBatchSummary) => {
  if (row.status === 'delivered' || row.status === 'completed') {
    return t('agentWorkspace.batches.statusDelivered')
  }
  if (row.status === 'refunded') return t('agentWorkspace.batches.statusRefunded')
  if (row.status === 'canceled') return t('agentWorkspace.batches.statusCanceled')
  return t('agentWorkspace.batches.statusProcessing')
}

const batchStatusBadgeClass = (row: AgentWorkspaceBatchSummary) => {
  if (row.status === 'delivered' || row.status === 'completed') {
    return 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
  }
  if (row.status === 'refunded' || row.status === 'canceled') {
    return 'border-border bg-secondary text-muted-foreground'
  }
  return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
}

const filteredBatches = computed(() => {
  if (batchStatusFilter.value === 'delivered') {
    return batches.value.filter((b) => b.status === 'delivered' || b.status === 'completed')
  }
  if (batchStatusFilter.value === 'processing') {
    return batches.value.filter((b) => b.status !== 'delivered' && b.status !== 'completed' && b.status !== 'refunded' && b.status !== 'canceled')
  }
  return batches.value
})

const loadBatches = async (page = 1) => {
  batchesLoading.value = true
  try {
    const res = await agentWorkspaceAPI.getBatches({
      page,
      page_size: batchPagination.value.page_size,
      status: batchStatusFilter.value === 'all' ? undefined : batchStatusFilter.value,
    })
    const payload = res.data?.data
    batches.value = Array.isArray(payload?.items) ? payload.items : Array.isArray(payload) ? payload : []
    const pg = payload?.pagination || res.data?.pagination
    if (pg) {
      batchPagination.value = pg
    }
  } catch {
    batches.value = []
  } finally {
    batchesLoading.value = false
  }
}

const changeBatchFilter = (flt: 'all' | 'delivered' | 'processing') => {
  if (batchStatusFilter.value === flt) return
  batchStatusFilter.value = flt
  void loadBatches(1)
}

const showBatchDrawer = ref(false)
const activeBatch = ref<AgentWorkspaceBatchSummary | null>(null)
const checkingBatchStatus = ref(false)
const cdkStatusMap = ref<Record<string, AgentWorkspaceCDKStatusItem>>({})

const activeBatchCodes = computed(() => activeBatch.value?.pure_codes || [])

const openBatchDetail = async (orderNo: string) => {
  try {
    const res = await agentWorkspaceAPI.getBatchDetail(orderNo)
    activeBatch.value = res.data?.data || null
    cdkStatusMap.value = {}
    if (activeBatch.value) {
      showBatchDrawer.value = true
    }
  } catch (err: any) {
    showBanner(err?.message || 'Failed to load batch detail', 'error')
  }
}

const handleCopyPureCards = async () => {
  const text = formatPureCardList(activeBatchCodes.value)
  if (!text) return
  try {
    await copyText(text)
    showBanner(t('agentWorkspace.batches.copiedPure', { count: activeBatchCodes.value.length }), 'success')
  } catch {
    showBanner('浏览器限制了自动剪贴板，请直接全选列表手动复制', 'error')
  }
}

const handleCopyCardsWithUrl = async () => {
  const url = activeBatch.value?.redemption_url || ''
  const text = formatCardWithRedemptionList(
    activeBatchCodes.value,
    url,
    t('agentWorkspace.batches.activationUrlLabel'),
  )
  if (!text) return
  try {
    await copyText(text)
    showBanner(t('agentWorkspace.batches.copiedWithUrl', { count: activeBatchCodes.value.length }), 'success')
  } catch {
    showBanner('浏览器限制了自动剪贴板，请直接全选列表手动复制', 'error')
  }
}

const handleExportPureTxt = () => {
  const text = formatPureCardList(activeBatchCodes.value)
  if (!text || !activeBatch.value) return
  const blob = new Blob([text], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `cards-${activeBatch.value.order_no}.txt`
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

const handleCheckBatchStatus = async () => {
  if (!activeBatch.value) return
  checkingBatchStatus.value = true
  try {
    const res = await agentWorkspaceAPI.checkBatchStatus(activeBatch.value.order_no)
    const items: AgentWorkspaceCDKStatusItem[] = Array.isArray(res.data?.data?.items)
      ? res.data.data.items
      : []
    const next: Record<string, AgentWorkspaceCDKStatusItem> = {}
    items.forEach((it) => {
      next[it.code] = it
    })
    cdkStatusMap.value = next
  } catch (err: any) {
    showBanner(err?.message || 'Status check unavailable', 'error')
  } finally {
    checkingBatchStatus.value = false
  }
}

const cdkStatusBadgeClass = (status: string) => {
  if (status === 'used') return 'bg-secondary text-muted-foreground'
  if (status === 'processing') return 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
  if (status === 'failed') return 'bg-destructive/15 text-destructive'
  return 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
}

const formatCdkStatusLabel = (item: AgentWorkspaceCDKStatusItem) => {
  if (item.status === 'used') return t('agentWorkspace.batches.cdkUsed')
  if (item.status === 'processing') return t('agentWorkspace.batches.cdkProcessing')
  if (item.status === 'failed') return t('agentWorkspace.batches.cdkFailed')
  return t('agentWorkspace.batches.cdkUnused')
}

// ==================== 4. Wallet Top-Up & Ledger ====================
const sanitizeIntegerAmount = (raw: unknown): string => {
  const digits = String(raw ?? '').replace(/[^\d]/g, '')
  return digits.replace(/^0+/, '')
}

const rechargeForm = reactive({
  amount: '500',
  channelId: 0,
})
const channels = ref<any[]>([])
const channelLoading = ref(false)
const recharging = ref(false)

const normalizedRechargeAmount = computed(() => sanitizeIntegerAmount(rechargeForm.amount))
const rechargeAmountInt = computed(() => {
  const s = normalizedRechargeAmount.value
  if (!s) return 0
  const n = Number(s)
  return Number.isSafeInteger(n) && n > 0 ? n : 0
})
const isRechargeAmountValid = computed(() => rechargeAmountInt.value >= 100)

const setRechargePreset = (preset: string) => {
  rechargeForm.amount = sanitizeIntegerAmount(preset)
}

const handleRechargeAmountInput = (event: Event) => {
  const input = event.target as HTMLInputElement | null
  const cleaned = sanitizeIntegerAmount(input?.value ?? '')
  rechargeForm.amount = cleaned
  if (input && input.value !== cleaned) {
    input.value = cleaned
  }
}

const EPAY_ALLOWED_CHANNEL_TYPES = new Set(['wechat', 'wxpay', 'alipay', 'qqpay'])

const loadChannelsForAmount = async (rawAmount: unknown) => {
  const amount = sanitizeIntegerAmount(rawAmount)
  const cents = amountToCents(amount)
  if (!cents || cents <= 0) {
    channels.value = []
    rechargeForm.channelId = 0
    return
  }
  channelLoading.value = true
  try {
    const res = await walletAPI.getPaymentChannels(amount)
    const rawList = Array.isArray(res.data?.data) ? res.data.data : []
    const allowedIds = Array.isArray(appStore.config?.wallet_recharge_channel_ids) &&
      appStore.config.wallet_recharge_channel_ids.length > 0
      ? new Set(appStore.config.wallet_recharge_channel_ids.map(Number))
      : null

    const filtered = rawList.filter((ch: any) => {
      const pType = String(ch?.provider_type || '').toLowerCase()
      const cType = String(ch?.channel_type || '').toLowerCase()
      if (pType === 'epay' && !EPAY_ALLOWED_CHANNEL_TYPES.has(cType)) return false
      if (allowedIds && !allowedIds.has(Number(ch?.id))) return false
      return Number(ch?.id) > 0
    })
    channels.value = filtered
    if (!filtered.some((c: any) => Number(c.id) === rechargeForm.channelId)) {
      rechargeForm.channelId = filtered[0] ? Number(filtered[0].id) : 0
    }
  } catch {
    channels.value = []
    rechargeForm.channelId = 0
  } finally {
    channelLoading.value = false
  }
}

const selectedRechargeChannel = computed(() =>
  channels.value.find((c: any) => Number(c.id) === rechargeForm.channelId) || null,
)

const selectedChannelFeeCents = computed(() => {
  const ch = selectedRechargeChannel.value
  if (!ch || ch.fee_policy !== 'customer_surcharge') return 0
  const cents = amountToCents(normalizedRechargeAmount.value)
  if (!cents || cents <= 0) return 0
  const rate = rateToBasisPoints(ch.fee_rate) || 0
  const fixedCents = amountToCents(ch.fixed_fee) || 0
  const feeCents = (calculateFeeCents(cents, rate) || 0) + fixedCents
  return feeCents > 0 ? feeCents : 0
})

const selectedChannelFeeDisplay = computed(() => {
  if (selectedChannelFeeCents.value <= 0) return ''
  return `¥${centsToAmount(selectedChannelFeeCents.value)}`
})

const rechargePrincipalDisplay = computed(() => {
  const cents = amountToCents(normalizedRechargeAmount.value)
  if (!cents || cents <= 0) return '0.00'
  return centsToAmount(cents)
})

const rechargePayableDisplay = computed(() => {
  const cents = amountToCents(normalizedRechargeAmount.value)
  if (!cents || cents <= 0) return '0.00'
  return centsToAmount(cents + selectedChannelFeeCents.value)
})

const submitRecharge = async () => {
  const amount = normalizedRechargeAmount.value
  if (!isRechargeAmountValid.value) {
    showBanner(t('agentWorkspace.recharge.minAmountHint'), 'error')
    return
  }
  const cents = amountToCents(amount)
  if (!cents || cents < 10000 || rechargeForm.channelId <= 0) return
  recharging.value = true
  try {
    const res = await walletAPI.recharge({
      amount,
      channel_id: rechargeForm.channelId,
    })
    const payload = res.data?.data || {}
    const rechargeNo = payload?.recharge?.recharge_no || payload?.recharge_no || ''
    if (rechargeNo) {
      await router.push(`/recharge-orders/${encodeURIComponent(rechargeNo)}`)
    }
  } catch (err: any) {
    showBanner(err?.message || 'Top-up failed', 'error')
  } finally {
    recharging.value = false
  }
}

const rechargeListLoading = ref(false)
const rechargeRows = ref<AgentWorkspaceRechargeRow[]>([])
const rechargePagination = ref({ page: 1, page_size: 20, total: 0, total_page: 1 })

const loadRecharges = async (page = 1) => {
  rechargeListLoading.value = true
  try {
    const res = await agentWorkspaceAPI.getLedger({ tab: 'recharges', page, page_size: 20 })
    const payload = res.data?.data
    rechargeRows.value = Array.isArray(payload?.items) ? payload.items : Array.isArray(payload) ? payload : []
    const pg = payload?.pagination || res.data?.pagination
    if (pg) rechargePagination.value = pg
  } catch {
    rechargeRows.value = []
  } finally {
    rechargeListLoading.value = false
  }
}

const txnLoading = ref(false)
const txnRows = ref<AgentWorkspaceTxnRow[]>([])
const txnPagination = ref({ page: 1, page_size: 20, total: 0, total_page: 1 })

const loadTransactions = async (page = 1) => {
  txnLoading.value = true
  try {
    const res = await agentWorkspaceAPI.getLedger({ tab: 'transactions', page, page_size: 20 })
    const payload = res.data?.data
    txnRows.value = Array.isArray(payload?.items) ? payload.items : Array.isArray(payload) ? payload : []
    const pg = payload?.pagination || res.data?.pagination
    if (pg) txnPagination.value = pg
  } catch {
    txnRows.value = []
  } finally {
    txnLoading.value = false
  }
}

const switchTab = (tab: WorkspaceTab) => {
  activeTab.value = tab
  if (tab === 'batches') {
    void loadBatches(1)
  } else if (tab === 'recharge') {
    void loadChannelsForAmount(rechargeForm.amount)
    void loadRecharges(1)
  } else if (tab === 'ledger') {
    void loadTransactions(1)
  }
}

let channelDebounceTimer: number | null = null
watch(
  () => rechargeForm.amount,
  (val) => {
    if (activeTab.value !== 'recharge') return
    if (channelDebounceTimer) window.clearTimeout(channelDebounceTimer)
    channelDebounceTimer = window.setTimeout(() => {
      void loadChannelsForAmount(val)
    }, 280)
  },
)

onMounted(async () => {
  await Promise.all([loadOverview(true), loadBatches(1)])
})
</script>
