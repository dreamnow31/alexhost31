package com.wdtt.plus.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AccountBalanceWallet
import androidx.compose.material.icons.filled.Devices
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.Switch
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.res.painterResource
import com.wdtt.plus.R
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import android.provider.Settings
import android.os.Build
import android.content.Intent
import android.net.Uri
import com.wdtt.plus.account.AccountApi
import com.wdtt.plus.account.AccountBillingHistoryItem
import com.wdtt.plus.account.AccountApiException
import com.wdtt.plus.account.AccountDevice
import com.wdtt.plus.account.AccountLocation
import com.wdtt.plus.account.AccountDevices
import com.wdtt.plus.account.AccountSessionStore
import com.wdtt.plus.account.AccountPlan
import com.wdtt.plus.account.AccountSummary
import com.wdtt.plus.account.AccountTariffs
import com.wdtt.plus.account.AccountSubscription
import com.wdtt.plus.account.TariffPurchase
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.text.DecimalFormat
import java.util.Locale
import java.util.UUID

@Composable
fun AccountDashboard(
    actionsExpandedState: androidx.compose.runtime.MutableState<Boolean>,
    projectExpandedState: androidx.compose.runtime.MutableState<Boolean>,
    scrollPosition: androidx.compose.runtime.MutableIntState,
    projectSupportDialogRequest: Int,
    onProjectSupportDialogRequestConsumed: () -> Unit,
) {
    var showInfo by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(projectSupportDialogRequest) {
        if (projectSupportDialogRequest > 0) showInfo = true
    }
    if (showInfo) {
        Column(Modifier.fillMaxSize()) {
            TextButton(onClick = { showInfo = false }) { Text("← Назад в кабинет") }
            Box(Modifier.weight(1f)) {
                InfoTab(
                    actionsExpandedState = actionsExpandedState,
                    projectExpandedState = projectExpandedState,
                    scrollPosition = scrollPosition,
                    projectSupportDialogRequest = projectSupportDialogRequest,
                    onProjectSupportDialogRequestConsumed = onProjectSupportDialogRequestConsumed,
                )
            }
        }
        return
    }

    val context = LocalContext.current
    val api = remember { AccountApi() }
    val sessionStore = remember { AccountSessionStore(context) }
    var accessToken by remember { mutableStateOf<String?>(null) }
    var isSessionLoading by remember { mutableStateOf(true) }
    var isDashboardLoading by remember { mutableStateOf(false) }
    var summary by remember { mutableStateOf<AccountSummary?>(null) }
    var tariffs by remember { mutableStateOf<AccountTariffs?>(null) }
    var plans by remember { mutableStateOf<List<AccountPlan>>(emptyList()) }
    var devices by remember { mutableStateOf<List<AccountDevice>>(emptyList()) }
    var selectedDeviceToRevoke by remember { mutableStateOf<AccountDevice?>(null) }
    var devicePolicy by remember { mutableStateOf<AccountDevices?>(null) }
    var locations by remember { mutableStateOf<List<AccountLocation>?>(null) }
    var locationMessage by rememberSaveable { mutableStateOf<String?>(null) }
    var billingHistory by remember { mutableStateOf<List<AccountBillingHistoryItem>?>(null) }
    var billingHistoryMessage by rememberSaveable { mutableStateOf<String?>(null) }
    var topUpAmount by rememberSaveable { mutableStateOf("500") }
    var paymentIdempotencyKey by rememberSaveable { mutableStateOf(UUID.randomUUID().toString()) }
    var paymentIdempotencyAmount by rememberSaveable { mutableStateOf<Long?>(null) }
    var selectedPlan by remember { mutableStateOf<AccountPlan?>(null) }
    var selectedCancellation by remember { mutableStateOf<TariffPurchase?>(null) }
    var immediatePurchaseKey by rememberSaveable { mutableStateOf(UUID.randomUUID().toString()) }
    var prepaidPurchaseKey by rememberSaveable { mutableStateOf(UUID.randomUUID().toString()) }
    var username by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    // Never persist the reveal state across activity/process recreation.
    var passwordVisible by remember { mutableStateOf(false) }
    var errorMessage by rememberSaveable { mutableStateOf<String?>(null) }
    var isBusy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    suspend fun handleAccountError(error: Throwable, fallback: String, requestToken: String?) {
        if (error is AccountApiException && error.httpStatusCode == 401 && requestToken != null) {
            // The durable token comparison and clear are one atomic operation.
            // A stale response must not clear credentials or overwrite newer UI state.
            val tokenWasCleared =
                withContext(Dispatchers.IO) { sessionStore.clearIfAccessTokenMatches(requestToken) } &&
                    accessToken == requestToken
            if (!tokenWasCleared) return
            accessToken = null
            isDashboardLoading = false
            summary = null
            tariffs = null
            plans = emptyList()
            devices = emptyList()
            devicePolicy = null
            locations = null
            locationMessage = null
            billingHistory = null
            billingHistoryMessage = null
            // A 401 invalidates the account boundary just like an explicit logout.
            // Never carry selections from the expired account into the next login.
            selectedDeviceToRevoke = null
            selectedPlan = null
            selectedCancellation = null
            password = ""
            passwordVisible = false
            paymentIdempotencyKey = UUID.randomUUID().toString()
            paymentIdempotencyAmount = null
            immediatePurchaseKey = UUID.randomUUID().toString()
            prepaidPurchaseKey = UUID.randomUUID().toString()
        }
        errorMessage = error.message ?: fallback
    }

    suspend fun refreshLocations(token: String) {
        try {
            val result = api.locations(token)
            if (shouldContinueAccountRefresh(accessToken, token)) {
                locations = result.locations
                locationMessage = null
            }
        } catch (error: Exception) {
            if (error is CancellationException) throw error
            if (!shouldContinueAccountRefresh(accessToken, token)) return
            if (error is AccountApiException && error.httpStatusCode == 401) {
                handleAccountError(error, "Сессия аккаунта завершилась.", token)
            } else {
                locations = emptyList()
                locationMessage = "Список локаций пока недоступен. Существующее подключение не изменено."
            }
        }
    }

    suspend fun refreshBillingHistory(token: String) {
        try {
            val result = api.billingHistory(token)
            if (shouldContinueAccountRefresh(accessToken, token)) {
                billingHistory = result.items
                billingHistoryMessage = null
            }
        } catch (error: Exception) {
            if (error is CancellationException) throw error
            if (!shouldContinueAccountRefresh(accessToken, token)) return
            if (error is AccountApiException && error.httpStatusCode == 401) {
                handleAccountError(error, "Сессия аккаунта завершилась.", token)
            } else {
                billingHistory = emptyList()
                billingHistoryMessage = "Единая история операций пока недоступна на сервере."
            }
        }
    }

    LaunchedEffect(sessionStore) {
        try {
            accessToken = withContext(Dispatchers.IO) { sessionStore.readAccessToken() }
        } catch (error: Exception) {
            if (error is CancellationException) throw error
            accessToken = null
            errorMessage = "Не удалось прочитать сохранённую сессию. Войдите в аккаунт повторно."
        } finally {
            isSessionLoading = false
        }
    }

    LaunchedEffect(accessToken) {
        val token = accessToken
        if (token == null) {
            isDashboardLoading = false
            return@LaunchedEffect
        }
        isDashboardLoading = true
        try {
            val currentDeviceId = withContext(Dispatchers.IO) { sessionStore.readDeviceId() }
            if (!shouldContinueAccountRefresh(accessToken, token)) return@LaunchedEffect
            if (currentDeviceId == null) {
                val deviceKey = Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID)
                    ?.takeIf { it.length >= 16 }
                if (deviceKey != null) {
                    val registered = try {
                        api.registerDevice(token, deviceKey, Build.MODEL.ifBlank { "Android" })
                    } catch (error: Exception) {
                        if (error is CancellationException) throw error
                        null
                    }
                    if (!shouldContinueAccountRefresh(accessToken, token)) return@LaunchedEffect
                    if (registered != null) {
                        withContext(Dispatchers.IO) { sessionStore.writeDeviceId(registered.id) }
                        if (!shouldContinueAccountRefresh(accessToken, token)) return@LaunchedEffect
                    }
                }
            }
            val accountSummary = api.summary(token)
            if (!shouldContinueAccountRefresh(accessToken, token)) return@LaunchedEffect
            val accountTariffs = api.tariffs(token)
            if (!shouldContinueAccountRefresh(accessToken, token)) return@LaunchedEffect
            val planCatalog = api.catalog()
            if (!shouldContinueAccountRefresh(accessToken, token)) return@LaunchedEffect
            val accountDevices = api.devices(token)
            if (!shouldContinueAccountRefresh(accessToken, token)) return@LaunchedEffect
            summary = accountSummary
            tariffs = accountTariffs
            plans = planCatalog
            devices = accountDevices.devices
            devicePolicy = accountDevices
            errorMessage = null
            refreshLocations(token)
            if (shouldContinueAccountRefresh(accessToken, token)) {
                refreshBillingHistory(token)
            }
        } catch (error: Exception) {
            if (error is CancellationException) throw error
            if (shouldContinueAccountRefresh(accessToken, token)) {
                handleAccountError(error, "Не удалось загрузить данные кабинета.", token)
            }
        } finally {
            // Do not let an older request hide the loading state of a newer session.
            if (shouldFinishAccountDashboardLoad(accessToken, token)) isDashboardLoading = false
        }
    }

    Column(
        modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        AccountBrandHeader(
            subtitle = if (accessToken == null) "Безопасный доступ к вашему аккаунту"
                else "Управление подпиской и VPN",
            connected = accessToken != null,
        )

        if (errorMessage != null) {
            Card(
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer),
            ) {
                Text(
                    errorMessage!!,
                    modifier = Modifier.fillMaxWidth().padding(14.dp),
                    color = MaterialTheme.colorScheme.onErrorContainer,
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
        }

        if (isSessionLoading) {
            Box(Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.Center) {
                CircularProgressIndicator()
            }
        } else if (accessToken == null) {
            Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
                Column(Modifier.fillMaxWidth().padding(18.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Filled.Lock, contentDescription = null)
                        Text("Вход в аккаунт", fontWeight = FontWeight.SemiBold, fontSize = 18.sp)
                    }
                    OutlinedTextField(
                        value = username,
                        onValueChange = { username = it; errorMessage = null },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("Логин или электронная почта") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email),
                    )
                    OutlinedTextField(
                        value = password,
                        onValueChange = { password = it; errorMessage = null },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("Пароль") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                        visualTransformation = accountPasswordVisualTransformation(passwordVisible),
                        trailingIcon = {
                            TextButton(
                                onClick = { passwordVisible = !passwordVisible },
                                modifier = Modifier.semantics {
                                    contentDescription =
                                        accountPasswordToggleLabel(passwordVisible)
                                },
                            ) {
                                Text(if (passwordVisible) "Скрыть" else "Показать")
                            }
                        },
                    )
                    Button(
                        onClick = {
                            scope.launch {
                                isBusy = true
                                errorMessage = null
                                try {
                                    val token = api.login(username, password)
                                    withContext(Dispatchers.IO) { sessionStore.writeAccessToken(token) }
                                    val deviceKey = Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID)
                                        ?.takeIf { it.length >= 16 }
                                    if (deviceKey != null) {
                                        val registered = try {
                                            api.registerDevice(token, deviceKey, Build.MODEL.ifBlank { "Android" })
                                        } catch (error: Exception) {
                                            if (error is CancellationException) throw error
                                            null
                                        }
                                        if (registered != null) {
                                            withContext(Dispatchers.IO) { sessionStore.writeDeviceId(registered.id) }
                                        }
                                    }
                                    password = ""
                                    passwordVisible = false
                                    username = ""
                                    // The accessToken change triggers the single canonical dashboard load below.
                                    accessToken = token
                                } catch (error: Exception) {
            if (error is CancellationException) throw error
                                    handleAccountError(error, "Не удалось войти в аккаунт.", null)
                                } finally {
                                    isBusy = false
                                }
                            }
                        },
                        enabled = !isBusy && username.isNotBlank() && password.isNotBlank(),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        if (isBusy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                        else Text("Войти")
                    }
                    Text(
                        "Пароль передаётся только по HTTPS. Токен сессии хранится с шифрованием Android Keystore.",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Сводка аккаунта", fontWeight = FontWeight.SemiBold, fontSize = 18.sp)
                Spacer(Modifier.weight(1f))
                OutlinedButton(
                    enabled = !isBusy && !isDashboardLoading,
                    onClick = {
                        scope.launch {
                            isBusy = true
                            errorMessage = null
                            val token = accessToken
                            if (token == null) {
                                isBusy = false
                                return@launch
                            }
                            try {
                                val accountSummary = api.summary(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                val accountTariffs = api.tariffs(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                val planCatalog = api.catalog()
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                val accountDevices = api.devices(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                summary = accountSummary
                                tariffs = accountTariffs
                                plans = planCatalog
                                devices = accountDevices.devices
                                devicePolicy = accountDevices
                                refreshLocations(token)
                                if (shouldContinueAccountRefresh(accessToken, token)) {
                                    refreshBillingHistory(token)
                                }
                            } catch (error: Exception) {
                                if (error is CancellationException) throw error
                                if (shouldContinueAccountRefresh(accessToken, token)) {
                                    handleAccountError(error, "Ошибка обновления.", token)
                                }
                            } finally {
                                // Release this request's gate for its own session, or after that
                                // session expires, without unlocking a newer account's request.
                                if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false
                            }
                        }
                    },
                ) {
                    Icon(Icons.Filled.Refresh, contentDescription = "Обновить")
                    Text("Обновить")
                }
            }
            if (isDashboardLoading) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                    Text(
                        "Загружаем данные личного кабинета…",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            AccountSummaryPair(
                first = { modifier ->
                    SummaryTile(
                        "Баланс",
                        summary?.balanceRub?.let { "${DecimalFormat("#,##0.00").format(it)} ₽" } ?: "—",
                        Icons.Filled.AccountBalanceWallet,
                        modifier,
                    )
                },
                second = { modifier ->
                    SummaryTile("Тариф", summary?.planName ?: "—", Icons.Filled.Info, modifier)
                },
            )
            Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
                Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("Пополнение баланса", fontWeight = FontWeight.SemiBold)
                    OutlinedTextField(
                        value = topUpAmount,
                        onValueChange = { value -> if (value.matches(Regex("\\d{0,7}([.,]\\d{0,2})?"))) topUpAmount = value },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("Сумма, ₽") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    )
                    Button(enabled = !isBusy && topUpAmount.replace(",", ".").toBigDecimalOrNull()?.let { it >= java.math.BigDecimal.ONE && it <= java.math.BigDecimal("1000000") } == true, onClick = {
                        val token = accessToken
                        if (token != null) scope.launch {
                            isBusy = true
                            errorMessage = null
                            var requestedAmount: Long? = null
                            var requestKey: String? = null
                            var intentCreated = false
                            try {
                                val amount = (topUpAmount.replace(",", ".").toBigDecimal() * java.math.BigDecimal(100)).longValueExact()
                                requestedAmount = amount
                                val keyForAmount = paymentIdempotencyKeyForAmount(
                                    currentKey = paymentIdempotencyKey,
                                    previousAmountKopecks = paymentIdempotencyAmount,
                                    requestedAmountKopecks = amount,
                                )
                                requestKey = keyForAmount
                                // Persist the key-to-amount binding before network I/O. If Android
                                // kills the process while the request is in flight, a retry of the
                                // same amount reuses the same idempotency key; a changed amount
                                // rotates it instead of reusing a key for a different request.
                                paymentIdempotencyKey = keyForAmount
                                paymentIdempotencyAmount = amount
                                val intent = api.createYooMoneyPayment(token, amount, keyForAmount)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                intentCreated = true
                                // A successful intent consumes this key. The next deliberate top-up
                                // starts fresh, while a failed request keeps the same key and amount
                                // so an ambiguous network retry cannot create a duplicate payment.
                                paymentIdempotencyKey = rotatePaymentIdempotencyKey(keyForAmount)
                                paymentIdempotencyAmount = null
                                val paymentUri = Uri.parse(intent.checkoutUrl)
                                require(isAllowedYooMoneyCheckoutUrl(intent.checkoutUrl)) { "Сервер вернул недопустимый адрес оплаты." }
                                val paymentType = intent.paymentTypes.firstOrNull() ?: "AC"
                                val checkout = paymentUri.buildUpon()
                                    .appendQueryParameter("receiver", intent.receiver)
                                    .appendQueryParameter("quickpay-form", intent.formType)
                                    .appendQueryParameter("sum", (intent.amountKopecks / 100.0).toString())
                                    .appendQueryParameter("label", intent.label)
                                    .appendQueryParameter("paymentType", paymentType)
                                    .build()
                                context.startActivity(Intent(Intent.ACTION_VIEW, checkout))
                            } catch (error: Exception) {
                                if (error is CancellationException) throw error
                                if (shouldContinueAccountRefresh(accessToken, token)) {
                                    if (!intentCreated && requestedAmount != null && requestKey != null) {
                                        paymentIdempotencyKey = requestKey
                                        paymentIdempotencyAmount = requestedAmount
                                    }
                                    handleAccountError(error, "Не удалось создать платёж.", token)
                                }
                            } finally { if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false }
                        }
                    }, modifier = Modifier.fillMaxWidth()) { Text("Перейти к оплате") }
                    Text("Зачисление произойдёт только после подтверждения платежа сервером YooMoney. Возврат из браузера не считается оплатой.", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            AccountSummaryPair(
                first = { modifier ->
                    SummaryTile("Подписка", summary?.subscriptionStatus ?: "—", Icons.Filled.Lock, modifier)
                },
                second = { modifier ->
                    SummaryTile("Осталось дней", summary?.remainingDays?.coerceAtLeast(0L)?.toString() ?: "—", Icons.Filled.Info, modifier)
                },
            )
            val used = summary?.trafficUsedBytes
            val quota = summary?.trafficQuotaBytes
            AccountSummaryPair(
                first = { modifier ->
                    SummaryTile(
                        "Трафик",
                        if (used != null && quota != null) "${formatBytes(used)} / ${formatBytes(quota)}" else "—",
                        Icons.Filled.Info,
                        modifier,
                    )
                },
                second = { modifier ->
                    SummaryTile("Ping", summary?.pingMs?.let { "$it мс" } ?: "—", Icons.Filled.Refresh, modifier)
                },
            )
            SummaryTile(
                "Устройства",
                accountDeviceCountLabel(
                    summaryDeviceCount = summary?.deviceCount,
                    loadedDeviceCount = devices.size.takeIf { devices.isNotEmpty() || !isDashboardLoading },
                    maxDevices = devicePolicy?.maxDevices,
                ),
                Icons.Filled.Devices,
            )

            AccountSectionHeading("Мои устройства", "Управление устройствами и доступом к VPN")
            if (devices.isEmpty()) {
                Text(
                    if (isDashboardLoading) "Загружаем список устройств…" else "Список устройств пуст или пока недоступен.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                devices.forEach { device ->
                    Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
                        Row(Modifier.fillMaxWidth().padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                Text(device.displayName, fontWeight = FontWeight.SemiBold)
                                Text("${device.platform} · ${device.billingStatus}", style = MaterialTheme.typography.bodySmall)
                                device.billingPeriodEndsAt?.let { Text("Оплачено до: $it", style = MaterialTheme.typography.bodySmall) }
                            }
                            TextButton(enabled = !isBusy, onClick = {
                                selectedDeviceToRevoke = device
                            }) { Text("Отключить") }
                        }
                    }
                }
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text("Локации VPN", fontWeight = FontWeight.SemiBold, fontSize = 18.sp)
                Spacer(Modifier.weight(1f))
                OutlinedButton(
                    enabled = !isBusy && !isDashboardLoading,
                    onClick = {
                        val token = accessToken
                        if (token != null) scope.launch {
                            isBusy = true
                            try {
                                refreshLocations(token)
                            } finally {
                                if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false
                            }
                        }
                    },
                ) { Text("Обновить") }
            }
            when {
                locationMessage != null -> Text(
                    locationMessage!!,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                locations == null -> Text(
                    "Загружаем доступные локации…",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                locations!!.isEmpty() -> Text(
                    "Для аккаунта пока нет доступных локаций.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                else -> {
                    locations.orEmpty().forEach { location ->
                        Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
                            Column(
                                Modifier.fillMaxWidth().padding(14.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Text(location.name, fontWeight = FontWeight.SemiBold)
                                Text(
                                    listOf(location.city, location.countryCode).filter { it.isNotBlank() }.joinToString(" · "),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                                val statusLabel = when (location.status) {
                                    "available" -> "Доступна"
                                    "busy" -> "Высокая нагрузка"
                                    "maintenance" -> "Техническое обслуживание"
                                    "offline" -> "Недоступна"
                                    else -> "Статус неизвестен"
                                }
                                Text(
                                    "$statusLabel · " + (location.loadPercent?.let { "Нагрузка: $it%" } ?: "Нагрузка неизвестна"),
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    color = when (location.status) {
                                        "available" -> MaterialTheme.colorScheme.primary
                                        "busy" -> MaterialTheme.colorScheme.tertiary
                                        "offline" -> MaterialTheme.colorScheme.error
                                        else -> MaterialTheme.colorScheme.onSurfaceVariant
                                    },
                                )
                            }
                        }
                    }
                    Text(
                        "Смена локации станет доступна после включения безопасной выдачи конфигурации сервером. Текущий VPN-профиль не затрагивается.",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            AccountSectionHeading("Активные тарифы", "Текущие подписки и автопродление")
            val activeTariffs = tariffs?.subscriptions.orEmpty()
            if (activeTariffs.isEmpty()) {
                Text(
                    if (isDashboardLoading) "Загружаем активные подписки…" else "Активные подписки не найдены.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                activeTariffs.forEach { subscription ->
                    SubscriptionCard(
                        subscription = subscription,
                        enabled = !isBusy,
                        onAutoRenewChange = { enabled ->
                            val token = accessToken
                            if (token != null) scope.launch {
                                isBusy = true
                                try {
                                    api.setSubscriptionAutoRenew(token, subscription.id, enabled)
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    val updatedTariffs = api.tariffs(token)
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    tariffs = updatedTariffs
                                } catch (error: Exception) {
                                    if (error is CancellationException) throw error
                                    if (shouldContinueAccountRefresh(accessToken, token)) {
                                        handleAccountError(error, "Не удалось изменить автопродление.", token)
                                    }
                                } finally { if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false }
                            }
                        },
                    )
                }
            }

            AccountSectionHeading("Ожидают активации", "Предоплаченные тарифы")
            val pendingPurchases = tariffs?.pendingActivation.orEmpty()
            if (pendingPurchases.isEmpty()) {
                Text(
                    if (isDashboardLoading) "Загружаем предоплаченные тарифы…" else "Предоплаченных тарифов в очереди нет.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                pendingPurchases.forEach { purchase ->
                    PendingTariffCard(
                        purchase = purchase,
                        enabled = !isBusy,
                        onActivate = {
                            val token = accessToken
                            if (token != null) scope.launch {
                                isBusy = true
                                errorMessage = null
                                try {
                                    api.activateTariffPurchase(token, purchase.id)
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    val updatedTariffs = api.tariffs(token)
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    val updatedSummary = api.summary(token)
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    tariffs = updatedTariffs
                                    summary = updatedSummary
                                } catch (error: Exception) {
                                    if (error is CancellationException) throw error
                                    if (shouldContinueAccountRefresh(accessToken, token)) {
                                        handleAccountError(error, "Не удалось активировать тариф.", token)
                                    }
                                } finally { if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false }
                            }
                        },
                        onCancel = { selectedCancellation = purchase },
                    )
                }
            }
            AccountSectionHeading("Каталог тарифов", "Выберите подходящий план обслуживания")
            if (plans.isEmpty()) {
                Text(
                    if (isDashboardLoading) "Загружаем каталог тарифов…" else "Публичные тарифы пока не опубликованы.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                plans.forEach { plan ->
                    Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
                        Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(plan.name, fontWeight = FontWeight.SemiBold)
                            Text(if (plan.priceOnRequest) "Цена по запросу" else "${DecimalFormat("#,##0.00").format(plan.monthlyPriceKopecks / 100.0)} ₽ / месяц · ${plan.includedDevices} устройств включено", style = MaterialTheme.typography.bodySmall)
                            if (!plan.priceOnRequest && plan.monthlyPriceKopecks > 0) {
                                Button(onClick = { selectedPlan = plan }, enabled = !isBusy, modifier = Modifier.fillMaxWidth()) {
                                    Text("Выбрать способ покупки")
                                }
                            }
                        }
                    }
                }
            }

            AccountSectionHeading("История покупок", "Все приобретённые тарифы")
            val purchaseHistory = tariffs?.purchaseHistory.orEmpty()
            if (purchaseHistory.isEmpty()) {
                Text(
                    if (isDashboardLoading) "Загружаем историю покупок…" else "Покупок пока нет.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                purchaseHistory.forEach { purchase ->
                    Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
                        Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(purchase.planName, fontWeight = FontWeight.SemiBold)
                            Text("Покупка: ${purchase.purchasedAt}", style = MaterialTheme.typography.bodySmall)
                            Text("Сумма: ${DecimalFormat("#,##0.00").format(purchase.priceKopecks / 100.0)} ₽ · Статус: ${purchase.status}", style = MaterialTheme.typography.bodySmall)
                        }
                    }
                }
            }

            AccountSectionHeading("Платежи и операции", "Пополнения, списания и возвраты средств")
            when {
                billingHistoryMessage != null -> Text(
                    billingHistoryMessage!!,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                billingHistory == null -> Text(
                    "Загружаем историю операций…",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                billingHistory?.isEmpty() == true -> Text(
                    "Финансовых операций пока нет.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                else -> billingHistory.orEmpty().forEach { item ->
                    Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
                        Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(
                                item.description.ifBlank { billingHistoryKindLabel(item.kind) },
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                "${formatBillingHistoryAmount(item)} · ${billingHistoryStatusLabel(item.status)}",
                                style = MaterialTheme.typography.bodySmall,
                            )
                            Text(item.createdAt, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            if (!item.provider.isNullOrBlank()) {
                                Text("Провайдер: ${item.provider}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
            }

            Text(
                devicePolicy?.let { policy ->
                    "В тариф включено ${policy.includedDevices} устройств. " +
                        "Дополнительное устройство — ${DecimalFormat("#,##0.00").format(policy.extraDeviceMonthlyKopecks / 100.0)} ₽/мес. " +
                        "Максимум — ${policy.maxDevices} устройств."
                } ?: if (isDashboardLoading) "Загружаем лимиты устройств…" else "Лимиты устройств пока недоступны.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            OutlinedButton(
                enabled = !isBusy,
                onClick = {
                    val token = accessToken
                    scope.launch {
                        isBusy = true
                        try {
                            performAccountLogout(
                                token = token,
                                logout = { api.logout(it) },
                                clearSession = {
                                    // Compare and clear under the session store lock. The
                                    // earlier UI check alone cannot protect a login that races
                                    // between that check and this durable write.
                                    withContext(Dispatchers.IO) {
                                        sessionStore.clearIfAccessTokenMatches(token)
                                    }
                                },
                                isCurrentSession = { shouldContinueAccountRefresh(accessToken, token.orEmpty()) },
                                onLocalSessionCleared = { serverConfirmed ->
                                    accessToken = null
                                    isDashboardLoading = false
                                    summary = null
                                    tariffs = null
                                    selectedDeviceToRevoke = null
                                    selectedPlan = null
                                    selectedCancellation = null
                                    plans = emptyList()
                                    devices = emptyList()
                                    devicePolicy = null
                                    locations = null
                                    locationMessage = null
                                    billingHistory = null
                                    billingHistoryMessage = null
                                    password = ""
                                    passwordVisible = false
                                    paymentIdempotencyKey = UUID.randomUUID().toString()
                                    paymentIdempotencyAmount = null
                                    immediatePurchaseKey = UUID.randomUUID().toString()
                                    prepaidPurchaseKey = UUID.randomUUID().toString()
                                    errorMessage = if (serverConfirmed) null else
                                        "Локальная сессия удалена, но сервер не подтвердил выход. При следующем запросе потребуется повторный вход."
                                },
                            ) ?: return@launch
                        } catch (error: Exception) {
                            if (error is CancellationException) throw error
                            if (shouldContinueAccountRefresh(accessToken, token.orEmpty())) {
                                errorMessage = "Не удалось безопасно очистить сохранённую сессию. Повторите выход."
                            }
                        } finally {
                            if (shouldFinishAccountDashboardLoad(accessToken, token.orEmpty())) {
                                isBusy = false
                            }
                        }
                    }
                },
                modifier = Modifier.fillMaxWidth(),
            ) { Text("Выйти из аккаунта") }
        }

        selectedPlan?.let { plan ->
        AlertDialog(
            onDismissRequest = { if (!isBusy) selectedPlan = null },
            title = { Text("Покупка тарифа") },
            text = { Text("${plan.name} · ${DecimalFormat("#,##0.00").format(plan.monthlyPriceKopecks / 100.0)} ₽. Покупка спишет средства с баланса. Выберите момент активации.") },
            confirmButton = {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TextButton(enabled = !isBusy, onClick = {
                        val token = accessToken
                        if (token != null) scope.launch {
                            isBusy = true
                            try {
                                api.purchaseTariff(token, plan.id, immediatePurchaseKey, true)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                val updatedSummary = api.summary(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                val updatedTariffs = api.tariffs(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                summary = updatedSummary
                                tariffs = updatedTariffs
                                refreshBillingHistory(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                errorMessage = null
                                immediatePurchaseKey = UUID.randomUUID().toString()
                                selectedPlan = null
                            } catch (error: Exception) {
                                if (error is CancellationException) throw error
                                if (shouldContinueAccountRefresh(accessToken, token)) {
                                    handleAccountError(error, "Не удалось купить тариф. Повторите попытку — запрос будет отправлен с тем же ключом.", token)
                                }
                            } finally { if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false }
                        }
                    }) { Text("Сразу") }
                    Button(enabled = !isBusy, onClick = {
                        val token = accessToken
                        if (token != null) scope.launch {
                            isBusy = true
                            try {
                                api.purchaseTariff(token, plan.id, prepaidPurchaseKey, false)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                val updatedSummary = api.summary(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                val updatedTariffs = api.tariffs(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                summary = updatedSummary
                                tariffs = updatedTariffs
                                refreshBillingHistory(token)
                                if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                errorMessage = null
                                prepaidPurchaseKey = UUID.randomUUID().toString()
                                selectedPlan = null
                            } catch (error: Exception) {
                                if (error is CancellationException) throw error
                                if (shouldContinueAccountRefresh(accessToken, token)) {
                                    handleAccountError(error, "Не удалось купить тариф. Повторите попытку — запрос будет отправлен с тем же ключом.", token)
                                }
                            } finally { if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false }
                        }
                    }) { Text("Впрок") }
                }
            },
            dismissButton = { TextButton(onClick = { selectedPlan = null }, enabled = !isBusy) { Text("Отмена") } },
        )
    }

    selectedCancellation?.let { purchase ->
            AlertDialog(
                onDismissRequest = { if (!isBusy) selectedCancellation = null },
                title = { Text("Отменить предоплаченный тариф?") },
                text = {
                    Text(
                        "Покупка «${purchase.planName}» будет отменена. На баланс вернётся ${DecimalFormat("#,##0.00").format(purchase.priceKopecks / 100.0)} ₽. Отменить можно только тариф, который ещё ожидает активации."
                    )
                },
                confirmButton = {
                    Button(
                        enabled = !isBusy,
                        onClick = {
                            val token = accessToken
                            if (token != null) scope.launch {
                                isBusy = true
                                errorMessage = null
                                try {
                                    val cancelled = api.cancelTariffPurchase(token, purchase.id)
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    // The server has confirmed the refund. Reflect that immediately so a
                                    // later dashboard refresh failure cannot make the user retry a refund.
                                    tariffs = AccountApi.withCancelledPurchase(
                                        tariffs ?: AccountTariffs(
                                            subscriptions = emptyList(),
                                            pendingActivation = emptyList(),
                                            purchaseHistory = emptyList(),
                                        ),
                                        cancelled,
                                    )
                                    selectedCancellation = null
                                    try {
                                        val updatedTariffs = api.tariffs(token)
                                        if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                        val updatedSummary = api.summary(token)
                                        if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                        tariffs = updatedTariffs
                                        summary = updatedSummary
                                        refreshBillingHistory(token)
                                        if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                        errorMessage = null
                                    } catch (error: Exception) {
                                        if (error is CancellationException) throw error
                                        if (shouldContinueAccountRefresh(accessToken, token)) {
                                            handleAccountError(error, "Покупка отменена, возврат подтверждён. Не удалось обновить баланс и историю — обновите кабинет.", token)
                                        }
                                    }
                                } catch (error: Exception) {
                                    if (error is CancellationException) throw error
                                    if (shouldContinueAccountRefresh(accessToken, token)) {
                                        handleAccountError(error, "Не удалось получить подтверждение отмены. Возможно, сервер уже выполнил возврат. Повторите запрос: повторная отмена безопасна и не создаст второй возврат.", token)
                                    }
                                } finally { if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false }
                            }
                        },
                    ) { Text("Отменить и вернуть деньги") }
                },
                dismissButton = {
                    TextButton(onClick = { selectedCancellation = null }, enabled = !isBusy) {
                        Text("Оставить покупку")
                    }
                },
            )
        }

        selectedDeviceToRevoke?.let { device ->
            AlertDialog(
                onDismissRequest = { if (!isBusy) selectedDeviceToRevoke = null },
                title = { Text("Отключить устройство?") },
                text = {
                    Text(
                        deviceRevocationConfirmationMessage(device.displayName)
                    )
                },
                confirmButton = {
                    Button(
                        enabled = !isBusy,
                        onClick = {
                            val token = accessToken
                            if (token != null) scope.launch {
                                isBusy = true
                                errorMessage = null
                                try {
                                    api.revokeDevice(token, device.id)
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    val currentDeviceId = withContext(Dispatchers.IO) { sessionStore.readDeviceId() }
                                    if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    if (currentDeviceId == device.id) {
                                        withContext(Dispatchers.IO) { sessionStore.clearDeviceId() }
                                        if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                    }
                                    selectedDeviceToRevoke = null
                                    try {
                                        val accountDevices = api.devices(token)
                                        if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                        val updatedSummary = api.summary(token)
                                        if (!shouldContinueAccountRefresh(accessToken, token)) return@launch
                                        devices = accountDevices.devices
                                        devicePolicy = accountDevices
                                        summary = updatedSummary
                                        errorMessage = null
                                    } catch (error: Exception) {
                                        if (error is CancellationException) throw error
                                        if (shouldContinueAccountRefresh(accessToken, token)) {
                                            handleAccountError(
                                                error,
                                                "Устройство отключено, но список не обновился. Нажмите «Обновить».",
                                                token
                                            )
                                        }
                                    }
                                } catch (error: Exception) {
                                    if (error is CancellationException) throw error
                                    if (shouldContinueAccountRefresh(accessToken, token)) {
                                        handleAccountError(error, "Не удалось подтвердить отключение устройства.", token)
                                    }
                                } finally {
                                    if (shouldFinishAccountDashboardLoad(accessToken, token)) isBusy = false
                                }
                            }
                        },
                    ) { Text("Отключить") }
                },
                dismissButton = {
                    TextButton(onClick = { selectedDeviceToRevoke = null }, enabled = !isBusy) {
                        Text("Оставить подключённым")
                    }
                },
            )
        }

        HorizontalDivider()
        Text("Платежи и пополнение баланса", fontWeight = FontWeight.SemiBold)
        Text(
            "Покупка тарифов списывает средства с внутреннего баланса. Внешняя оплата и подтверждение YooMoney выполняются отдельным платёжным процессом.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        OutlinedButton(onClick = { showInfo = true }, modifier = Modifier.fillMaxWidth()) {
            Text("Справка и диагностика")
        }
    }
}


@Composable
private fun AccountSectionHeading(title: String, subtitle: String) {
    Column(
        modifier = Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 2.dp),
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        Text(
            title,
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.Bold,
            color = MaterialTheme.colorScheme.onSurface,
        )
        Text(
            subtitle,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun SubscriptionCard(
    subscription: AccountSubscription,
    enabled: Boolean,
    onAutoRenewChange: (Boolean) -> Unit,
) {
    Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
        Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(subscription.planName, fontWeight = FontWeight.SemiBold)
            Text("Статус: ${subscription.status}", style = MaterialTheme.typography.bodySmall)
            Text("Окончание: ${subscription.endsAt ?: "—"}", style = MaterialTheme.typography.bodySmall)
            Text("Цена: ${DecimalFormat("#,##0.00").format(subscription.priceKopecks / 100.0)} ₽", style = MaterialTheme.typography.bodySmall)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Автопродление", modifier = Modifier.weight(1f))
                Switch(checked = subscription.autoRenew, onCheckedChange = onAutoRenewChange, enabled = enabled)
            }
        }
    }
}

@Composable
private fun PendingTariffCard(
    purchase: TariffPurchase,
    enabled: Boolean,
    onActivate: () -> Unit,
    onCancel: () -> Unit,
) {
    Card(
                        shape = MaterialTheme.shapes.large,
                        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    ) {
        Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(purchase.planName, fontWeight = FontWeight.SemiBold)
            Text("Куплен: ${purchase.purchasedAt}", style = MaterialTheme.typography.bodySmall)
            Text("Стоимость: ${DecimalFormat("#,##0.00").format(purchase.priceKopecks / 100.0)} ₽", style = MaterialTheme.typography.bodySmall)
            Button(onClick = onActivate, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
                Text("Активировать")
            }
            OutlinedButton(onClick = onCancel, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
                Text("Отменить и вернуть деньги")
            }
        }
    }
}

internal fun accountDeviceCountLabel(
    summaryDeviceCount: Int?,
    loadedDeviceCount: Int?,
    maxDevices: Int?,
): String {
    val current = summaryDeviceCount ?: loadedDeviceCount
    return "${current?.toString() ?: "—"} / ${maxDevices?.toString() ?: "—"}"
}

@Composable
private fun AccountBrandHeader(subtitle: String, connected: Boolean) {
    Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.primaryContainer)) {
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            val compact = accountHeaderUsesCompactLayout(maxWidth.value, LocalDensity.current.fontScale)
            if (compact) {
                Column(
                    Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            painter = painterResource(R.drawable.ic_alexhost31_brand),
                            contentDescription = null,
                            modifier = Modifier.size(48.dp),
                            tint = androidx.compose.ui.graphics.Color.Unspecified,
                        )
                        Column(
                            Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(3.dp),
                        ) {
                            Text("AlexHost31", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
                            Text("Личный кабинет", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                            Text(
                                subtitle,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    Text(
                        if (connected) "ВЫ ВОШЛИ" else "ГОСТЬ",
                        modifier = Modifier.align(Alignment.End),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.primary,
                        fontWeight = FontWeight.Bold,
                    )
                }
            } else {
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = 18.dp, vertical = 20.dp),
                    horizontalArrangement = Arrangement.spacedBy(14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(
                        painter = painterResource(R.drawable.ic_alexhost31_brand),
                        contentDescription = null,
                        modifier = Modifier.size(54.dp),
                        tint = androidx.compose.ui.graphics.Color.Unspecified,
                    )
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text("AlexHost31", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
                        Text("Личный кабинет", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                        Text(
                            subtitle,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Text(
                        if (connected) "ВЫ ВОШЛИ" else "ГОСТЬ",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.primary,
                        fontWeight = FontWeight.Bold,
                    )
                }
            }
        }
    }
}

internal fun accountHeaderUsesCompactLayout(widthDp: Float, fontScale: Float = 1f): Boolean =
    widthDp < (380f * fontScale.coerceAtLeast(1f)).toInt().toFloat()

internal fun accountSummaryUsesSingleColumn(widthDp: Float, fontScale: Float = 1f): Boolean =
    widthDp < (420f * fontScale.coerceAtLeast(1f)).toInt().toFloat()

@Composable
private fun AccountSummaryPair(
    first: @Composable (Modifier) -> Unit,
    second: @Composable (Modifier) -> Unit,
) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        if (accountSummaryUsesSingleColumn(maxWidth.value, LocalDensity.current.fontScale)) {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                first(Modifier.fillMaxWidth())
                second(Modifier.fillMaxWidth())
            }
        } else {
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                first(Modifier.weight(1f))
                second(Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun SummaryTile(
    title: String,
    value: String,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    modifier: Modifier = Modifier,
) {
    Card(
        modifier = modifier,
        shape = MaterialTheme.shapes.large,
        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
    ) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 14.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(21.dp))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(title, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(value, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
            }
        }
    }
}

internal fun accountPasswordVisualTransformation(isVisible: Boolean): VisualTransformation =
    if (isVisible) VisualTransformation.None else PasswordVisualTransformation()

internal fun accountPasswordToggleLabel(isVisible: Boolean): String =
    if (isVisible) "Скрыть пароль" else "Показать пароль"

private fun formatBytes(bytes: Long): String {
    if (bytes < 0) return "—"
    if (bytes < 1_000_000_000L) return String.format(Locale.getDefault(), "%.0f МБ", bytes / 1_000_000.0)
    return String.format(Locale.getDefault(), "%.2f ГБ", bytes / 1_000_000_000.0)
}


internal fun shouldContinueAccountRefresh(activeToken: String?, requestToken: String): Boolean =
    activeToken == requestToken

internal fun shouldFinishAccountDashboardLoad(activeToken: String?, requestToken: String): Boolean =
    activeToken == requestToken || activeToken == null

internal suspend fun performAccountLogout(
    token: String?,
    logout: suspend (String) -> Unit,
    clearSession: suspend () -> Boolean,
    isCurrentSession: () -> Boolean = { true },
    onLocalSessionCleared: (serverConfirmed: Boolean) -> Unit = {},
): Boolean? {
    var serverConfirmed = token == null
    var cancellation: CancellationException? = null
    if (token != null) {
        try {
            logout(token)
            serverConfirmed = true
        } catch (error: CancellationException) {
            cancellation = error
        } catch (_: Exception) {
            serverConfirmed = false
        }
    }

    // A logout response from an old account must never revoke a newer login.
    if (!isCurrentSession()) {
        cancellation?.let { throw it }
        return null
    }
    // Local revocation must finish even if the screen coroutine is cancelled.
    // The durable compare-and-clear is the final authority: the in-memory check
    // above can become stale before this operation obtains the session lock.
    val sessionWasCleared = withContext(NonCancellable) {
        clearSession().also { cleared ->
            if (cleared) onLocalSessionCleared(serverConfirmed)
        }
    }
    if (!sessionWasCleared) {
        cancellation?.let { throw it }
        return null
    }
    cancellation?.let { throw it }
    return serverConfirmed
}

internal fun isAllowedYooMoneyCheckoutUrl(value: String): Boolean {
    val uri = runCatching { java.net.URI(value) }.getOrNull() ?: return false
    return uri.scheme?.equals("https", ignoreCase = true) == true &&
        uri.host?.equals("yoomoney.ru", ignoreCase = true) == true &&
        (uri.port == -1 || uri.port == 443) &&
        uri.userInfo == null && uri.fragment == null &&
        uri.rawPath == "/quickpay/confirm"
}

internal fun paymentIdempotencyKeyForAmount(
    currentKey: String,
    previousAmountKopecks: Long?,
    requestedAmountKopecks: Long,
    nextKey: String = UUID.randomUUID().toString(),
): String {
    require(requestedAmountKopecks > 0) { "Сумма платежа должна быть положительной." }
    return if (previousAmountKopecks == null || previousAmountKopecks == requestedAmountKopecks) {
        currentKey
    } else {
        rotatePaymentIdempotencyKey(currentKey, nextKey)
    }
}

internal fun rotatePaymentIdempotencyKey(currentKey: String, nextKey: String = UUID.randomUUID().toString()): String {
    require(currentKey.length in 8..128) { "Некорректный текущий ключ платежа." }
    require(nextKey.length in 8..128 && nextKey != currentKey) { "Новый ключ платежа должен быть новым значением длиной 8–128 символов." }
    return nextKey
}

internal fun billingHistoryKindLabel(kind: String): String = when (kind) {
    "top_up" -> "Пополнение баланса"
    "refund" -> "Возврат средств"
    "payment" -> "Платёж"
    "subscription_charge" -> "Оплата подписки"
    "tariff_purchase" -> "Покупка тарифа"
    "device_charge" -> "Оплата дополнительного устройства"
    else -> kind.replace('_', ' ').replaceFirstChar { it.uppercase() }
}

internal fun billingHistoryStatusLabel(status: String): String = when (status.lowercase()) {
    "completed", "confirmed", "succeeded" -> "Успешно"
    "pending", "processing" -> "В обработке"
    "refunded" -> "Возвращено"
    "failed" -> "Ошибка"
    "cancelled", "canceled" -> "Отменено"
    else -> status.ifBlank { "Статус неизвестен" }
}

internal fun formatBillingHistoryAmount(item: AccountBillingHistoryItem): String {
    val amountValue = java.math.BigDecimal.valueOf(item.amountKopecks).abs()
        .divide(java.math.BigDecimal.valueOf(100))
    val amount = DecimalFormat("#,##0.00").format(amountValue)
    val signedAmount = when {
        item.amountKopecks > 0 -> "+$amount"
        item.amountKopecks < 0 -> "-$amount"
        else -> amount
    }
    return if (item.currency.equals("RUB", ignoreCase = true) || item.currency.equals("RUR", ignoreCase = true)) {
        "$signedAmount ₽"
    } else {
        "$signedAmount ${item.currency.ifBlank { "—" }}"
    }
}

internal fun deviceRevocationConfirmationMessage(displayName: String): String =
    "Устройство «$displayName» потеряет доступ к аккаунту и VPN. Это действие не удаляет сам аккаунт. Продолжить?"
