package com.wdtt.plus.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.wdtt.plus.AccountLocation
import com.wdtt.plus.AccountLocationCatalog

internal fun accountLocationStatusLabel(location: AccountLocation): String = when (location.status) {
    "available" -> "Доступна"
    "busy" -> "Высокая нагрузка"
    else -> "Недоступна"
}

internal fun accountLocationLoadLabel(loadPercent: Int?): String =
    loadPercent?.let { "Нагрузка: $it%" } ?: "Нагрузка неизвестна"

@Composable
internal fun AccountLocationsCard(
    catalog: AccountLocationCatalog?,
    username: String?,
    loading: Boolean,
    error: String?,
    onRefresh: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    "VPN-локации",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                OutlinedButton(onClick = onRefresh, enabled = !loading && !username.isNullOrBlank()) {
                    Text(if (loading) "Загрузка…" else "Обновить")
                }
            }
            when {
                username.isNullOrBlank() -> Text(
                    "Войдите в личный кабинет, чтобы увидеть доступные страны и серверы.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                catalog == null -> Text(
                    if (loading) "Загружаем доступные локации…" else "Список локаций пока не получен.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                catalog.locations.isEmpty() -> Text(
                    "Для аккаунта пока нет доступных локаций. Проверьте подписку или обратитесь в поддержку.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                else -> catalog.locations.forEach { location ->
                    Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                location.name,
                                style = MaterialTheme.typography.bodyLarge,
                                fontWeight = FontWeight.SemiBold,
                            )
                            if (location.id == catalog.currentRegionId) {
                                Text(
                                    "Текущая",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.primary,
                                )
                            }
                        }
                        Text(
                            location.countryCode,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                accountLocationStatusLabel(location),
                                style = MaterialTheme.typography.labelMedium,
                                color = when (location.status) {
                                    "available" -> MaterialTheme.colorScheme.primary
                                    "busy" -> MaterialTheme.colorScheme.tertiary
                                    else -> MaterialTheme.colorScheme.error
                                },
                            )
                            Text(
                                accountLocationLoadLabel(location.loadPercent),
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
            if (!error.isNullOrBlank()) {
                Text(error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
            }
            Text(
                "Статус региона определяется по последнему сигналу сервера. Выбор и перенос аккаунта появятся после внедрения и проверки выдачи VPN-конфигурации.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
