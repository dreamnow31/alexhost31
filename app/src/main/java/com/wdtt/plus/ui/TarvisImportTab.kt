package com.wdtt.plus.ui

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.net.Uri
import android.view.WindowManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.wdtt.plus.AdminConsoleApi
import com.wdtt.plus.AdminConsoleRegion
import com.wdtt.plus.AdminTarvisImportOperation
import com.wdtt.plus.AdminTarvisImportStatus
import com.wdtt.plus.TarvisImportPreview
import com.wdtt.plus.TarvisImportPreviewClient
import com.wdtt.plus.TarvisImportPreviewParser
import com.wdtt.plus.WdttTransferCodec
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import java.nio.charset.StandardCharsets
import java.text.DateFormat
import java.util.Date
import java.util.Locale
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val MAX_TARVIS_FILE_BYTES = 24_000_000

@Composable
fun TarvisImportTab(api: AdminConsoleApi) {
    val context = LocalContext.current
    val activity = remember(context) { context.findActivity() }
    DisposableEffect(activity) {
        val window = activity?.window
        val hadSecureFlag = window?.attributes?.flags?.and(WindowManager.LayoutParams.FLAG_SECURE) != 0
        window?.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        onDispose {
            if (window != null && !hadSecureFlag) {
                window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            }
        }
    }
    val scope = rememberCoroutineScope()
    var selectedUri by remember { mutableStateOf<Uri?>(null) }
    var password by remember { mutableStateOf("") }
    var preview by remember { mutableStateOf<TarvisImportPreview?>(null) }
    var selectedClientIds by remember { mutableStateOf<Set<String>>(emptySet()) }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var regions by remember { mutableStateOf<List<AdminConsoleRegion>>(emptyList()) }
    var selectedRegionId by remember { mutableStateOf("") }
    var regionMenuExpanded by remember { mutableStateOf(false) }
    var regionLoading by remember { mutableStateOf(true) }
    var stageBusy by remember { mutableStateOf(false) }
    var stageIdempotencyKey by remember { mutableStateOf("") }
    var stagedOperation by remember { mutableStateOf<AdminTarvisImportOperation?>(null) }
    var operationStatus by remember { mutableStateOf<AdminTarvisImportStatus?>(null) }

    val selectedRegion = regions.firstOrNull { it.id == selectedRegionId }

    LaunchedEffect(api) {
        regionLoading = true
        try {
            regions = api.listTarvisImportRegions()
            if (selectedRegionId.isBlank()) selectedRegionId = regions.firstOrNull()?.id.orEmpty()
        } catch (failure: Exception) {
            error = failure.message ?: "Не удалось получить список локаций."
        } finally {
            regionLoading = false
        }
    }

    val documentPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
    ) { uri ->
        selectedUri = uri
        preview = null
        selectedClientIds = emptySet()
        error = ""
        password = ""
        stageIdempotencyKey = ""
        stagedOperation = null
        operationStatus = null
    }

    Column(
        modifier = Modifier.fillMaxSize().padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text("Импорт резервной копии TARVIS", style = MaterialTheme.typography.titleLarge)
        Text(
            "Выберите зашифрованный файл .wdtt. Файл расшифровывается только в памяти устройства; пароль и исходные ключи клиентов не сохраняются.",
            style = MaterialTheme.typography.bodyMedium,
        )
        OutlinedButton(
            onClick = { documentPicker.launch(arrayOf("*/*")) },
            enabled = !busy && !stageBusy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text(if (selectedUri == null) "Выбрать файл резервной копии" else "Выбрать другой файл") }

        selectedUri?.let {
            Text("Файл выбран", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                label = { Text("Пароль резервной копии") },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                enabled = !busy,
            )
            Button(
                onClick = {
                    val uri = selectedUri ?: return@Button
                    val secret = password.toCharArray()
                    password = ""
                    busy = true
                    error = ""
                    preview = null
                    stagedOperation = null
                    operationStatus = null
                    scope.launch {
                        try {
                            val parsed = withContext(Dispatchers.IO) {
                                val encryptedBytes = readBoundedDocument(context, uri)
                                try {
                                    val encryptedDocument = decodeTarvisUtf8Strict(encryptedBytes)
                                    val decrypted = WdttTransferCodec.decryptServerBackup(encryptedDocument, secret)
                                    TarvisImportPreviewParser.parse(
                                        decrypted,
                                        System.currentTimeMillis() / 1000L,
                                    )
                                } finally {
                                    encryptedBytes.fill(0)
                                    secret.fill('\u0000')
                                }
                            }
                            preview = parsed
                            selectedClientIds = emptySet()
                        } catch (failure: Exception) {
                            secret.fill('\u0000')
                            if (failure is CancellationException) throw failure
                            error = failure.message ?: "Не удалось прочитать резервную копию."
                        } finally {
                            busy = false
                        }
                    }.also { job -> job.invokeOnCompletion { secret.fill('\u0000') } }
                },
                enabled = !busy && !stageBusy && selectedUri != null && password.isNotEmpty(),
                modifier = Modifier.fillMaxWidth(),
            ) { Text(if (busy) "Проверка резервной копии..." else "Расшифровать и показать предпросмотр") }
        }

        if (busy) CircularProgressIndicator()
        if (error.isNotBlank()) {
            Text(error, color = MaterialTheme.colorScheme.error)
        }

        preview?.let { result ->
            Card(modifier = Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("Источник: ${result.sourceHost}", style = MaterialTheme.typography.titleMedium)
                    Text("Создана: ${result.createdAt}")
                    Text("Клиентов: ${result.clients.size}")
                    Text("Активных: ${result.activeCount} · Истекших: ${result.expiredCount} · Отключённых: ${result.disabledCount}")
                }
            }
            Text(
                "Безопасный предпросмотр. Исходный файл, пароли и VPN-ключи не отправляются.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.primary,
            )
            Text("Выбрано клиентов: ${selectedClientIds.size} из ${result.clients.size}", style = MaterialTheme.typography.titleSmall)
            Text(
                "При сетевой ошибке повторяйте запрос с тем же набором. Для новой партии выберите файл заново.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                OutlinedButton(
                    onClick = {
                        selectedClientIds = allTarvisClientIds(result.clients)
                            stagedOperation = null
                        operationStatus = null
                    },
                    enabled = !busy && !stageBusy && stagedOperation == null && selectedClientIds.size != result.clients.size,
                    modifier = Modifier.weight(1f),
                ) { Text("Выбрать всех") }
                OutlinedButton(
                    onClick = {
                        selectedClientIds = emptySet()
                            stagedOperation = null
                        operationStatus = null
                    },
                    enabled = !busy && !stageBusy && stagedOperation == null && selectedClientIds.isNotEmpty(),
                    modifier = Modifier.weight(1f),
                ) { Text("Снять выбор") }
            }
            Text("Целевая локация", style = MaterialTheme.typography.titleSmall)
            Box {
                OutlinedButton(
                    onClick = { regionMenuExpanded = true },
                    enabled = !busy && !stageBusy && stagedOperation == null && regions.isNotEmpty(),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        selectedRegion?.let { region ->
                            "${region.name} · ${region.countryCode} · ${region.city}" +
                                (region.loadPercent?.let { " · загрузка $it%" } ?: "") +
                                " · ${region.status}"
                        } ?: if (regionLoading) "Загрузка локаций..." else "Нет доступных локаций",
                    )
                }
                DropdownMenu(
                    expanded = regionMenuExpanded,
                    onDismissRequest = { regionMenuExpanded = false },
                ) {
                    regions.forEach { region ->
                        DropdownMenuItem(
                            text = {
                                val statusLabel = if (region.maintenance) "обслуживание" else region.status
                                Text(
                                    "${region.name} · ${region.countryCode} · ${region.city}" +
                                        (region.loadPercent?.let { " · $it%" } ?: "") +
                                        " · $statusLabel",
                                )
                            },
                            onClick = {
                                selectedRegionId = region.id
                                            stagedOperation = null
                                operationStatus = null
                                regionMenuExpanded = false
                            },
                        )
                    }
                }
            }
            Button(
                onClick = {
                    val resultToStage = preview ?: return@Button
                    val key = stageIdempotencyKey.ifBlank { UUID.randomUUID().toString() }
                    stageIdempotencyKey = key
                    stageBusy = true
                    error = ""
                    scope.launch {
                        try {
                            val selectedClients = resultToStage.clients.filter { it.rowId in selectedClientIds }
                            stagedOperation = api.stageTarvisImport(
                                selectedRegionId,
                                resultToStage,
                                key,
                                selectedClients,
                            )
                            operationStatus = api.getTarvisImportStatus(stagedOperation!!.operationId)
                        } catch (failure: Exception) {
                            error = failure.message ?: "Не удалось подготовить импорт TARVIS."
                        } finally {
                            stageBusy = false
                        }
                    }
                },
                enabled = !busy && !stageBusy && stagedOperation == null && selectedRegion != null && selectedClientIds.isNotEmpty(),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(if (stageBusy) "Сохранение черновика импорта..." else "Подготовить импорт (без создания доступа)")
            }
            if (stageBusy) CircularProgressIndicator()
            stagedOperation?.let { operation ->
                Card(modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text("Черновик импорта сохранён", style = MaterialTheme.typography.titleMedium)
                        Text("Операция: ${operation.operationId}")
                        Text("Клиентов: ${operation.clientCount} · Состояние: ${operationStatus?.state ?: operation.state}")
                        Text(
                            "Аккаунты, подписки и VPN-доступ пока не создавались.",
                            style = MaterialTheme.typography.bodySmall,
                        )
                        OutlinedButton(
                            onClick = {
                                stageBusy = true
                                scope.launch {
                                    try {
                                        operationStatus = api.getTarvisImportStatus(operation.operationId)
                                        error = ""
                                    } catch (failure: Exception) {
                                        error = failure.message ?: "Не удалось обновить статус операции."
                                    } finally {
                                        stageBusy = false
                                    }
                                }
                            },
                            enabled = !stageBusy,
                        ) { Text("Обновить статус") }
                        operationStatus?.clients?.forEach { client ->
                            Text(
                                "${client.sourceLabel.ifBlank { "Клиент ${client.clientIndex + 1}" }}: ${client.state}" +
                                    (client.failureCode?.let { " ($it)" } ?: ""),
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }
            }
            LazyColumn(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(result.clients, key = { it.rowId }) { client ->
                    TarvisImportClientCard(
                        client = client,
                        selected = client.rowId in selectedClientIds,
                        enabled = !busy && !stageBusy && stagedOperation == null,
                        onSelectedChange = { selected ->
                            selectedClientIds = updateTarvisClientSelection(selectedClientIds, client.rowId, selected)
                                    stagedOperation = null
                            operationStatus = null
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun TarvisImportClientCard(
    client: TarvisImportPreviewClient,
    selected: Boolean,
    enabled: Boolean,
    onSelectedChange: (Boolean) -> Unit,
) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Checkbox(
                    checked = selected,
                    onCheckedChange = onSelectedChange,
                    enabled = enabled,
                    modifier = Modifier.semantics {
                        contentDescription = "Выбрать клиента ${client.label.ifBlank { "без названия" }}"
                    },
                )
                Text(
                    client.label.ifBlank { "Клиент без названия" },
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.weight(1f),
                )
            }
            Text(
                when (client.accessStatus) {
                    "active" -> "Активен"
                    "expired" -> "Срок истёк"
                    else -> "Отключён"
                },
                color = if (client.accessStatus == "active") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                if (client.neverExpires) "Срок: бессрочно"
                else "Окончание: ${formatImportExpiry(client.expiresAtUnix)}",
                style = MaterialTheme.typography.bodySmall,
            )
            Text("Трафик: ↓ ${formatImportBytes(client.downBytes)} · ↑ ${formatImportBytes(client.upBytes)}")
            if (client.quotaMode == "split") {
                val downloadQuota = client.downloadQuotaBytes?.let(::formatImportBytes) ?: "без лимита"
                val uploadQuota = client.uploadQuotaBytes?.let(::formatImportBytes) ?: "без лимита"
                if (client.downloadQuotaBytes != null || client.uploadQuotaBytes != null) {
                    Text("Раздельная квота: ↓ $downloadQuota · ↑ $uploadQuota")
                }
            } else {
                client.quotaBytes?.let { Text("Квота: ${formatImportBytes(it)}") }
            }
            client.speedLimitMbps?.let { Text("Общий лимит скорости: $it Мбит/с") }
            if (client.downloadKbps > 0 || client.uploadKbps > 0) {
                Text("Скорость: ↓ ${client.downloadKbps} Кбит/с · ↑ ${client.uploadKbps} Кбит/с")
            }
        }
    }
}

internal fun updateTarvisClientSelection(current: Set<String>, rowId: String, selected: Boolean): Set<String> =
    if (selected) current + rowId else current - rowId

internal fun allTarvisClientIds(clients: List<TarvisImportPreviewClient>): Set<String> =
    clients.mapTo(linkedSetOf()) { it.rowId }

private fun Context.findActivity(): Activity? {
    var current: Context = this
    while (current is ContextWrapper && current !is Activity) {
        current = current.baseContext
    }
    return current as? Activity
}

private class WipingByteArrayOutputStream : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

private fun readBoundedDocument(context: Context, uri: Uri): ByteArray {
    val input = context.contentResolver.openInputStream(uri)
        ?: throw IllegalArgumentException("Не удалось открыть выбранный файл.")
    return input.use(::readBoundedTarvisStream)
}

internal fun readBoundedTarvisStream(input: InputStream): ByteArray {
    val output = WipingByteArrayOutputStream()
    val buffer = ByteArray(16 * 1024)
    try {
        var total = 0
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            if (count == 0) continue
            total += count
            require(total <= MAX_TARVIS_FILE_BYTES) { "Файл резервной копии слишком большой." }
            output.write(buffer, 0, count)
        }
        require(total in 1..MAX_TARVIS_FILE_BYTES) { "Файл резервной копии пуст или слишком большой." }
        return output.toByteArray()
    } finally {
        buffer.fill(0)
        output.wipe()
    }
}

internal fun decodeTarvisUtf8Strict(bytes: ByteArray): String = try {
    StandardCharsets.UTF_8.newDecoder()
        .onMalformedInput(CodingErrorAction.REPORT)
        .onUnmappableCharacter(CodingErrorAction.REPORT)
        .decode(ByteBuffer.wrap(bytes))
        .toString()
} catch (_: CharacterCodingException) {
    throw IllegalArgumentException("Файл резервной копии содержит некорректный UTF-8.")
}

internal fun formatImportBytes(value: Long): String = when {
    value >= 1_000_000_000L -> "%.2f GB".format(Locale.ROOT, value / 1_000_000_000.0)
    value >= 1_000_000L -> "%.2f MB".format(Locale.ROOT, value / 1_000_000.0)
    else -> "$value B"
}

internal fun formatImportExpiry(unixSeconds: Long?): String =
    unixSeconds?.let {
        DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(it * 1_000L))
    } ?: "не указано"
