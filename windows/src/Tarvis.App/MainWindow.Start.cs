using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Tarvis.Core;

namespace Tarvis.App;

internal sealed partial class MainWindow
{
    private FrameworkElement? gettingStarted, connectionHero, connectionSummary, serverContinue;
    private readonly TextBlock connectionExplanation = Paragraph("");
    private readonly TextBlock serverOverview = Paragraph("");
    private FrameworkElement? serverSetupSteps, serverTools;
    private Button? connectionDetails;
    private Button? addConnectionAction;
    private FrameworkElement? startServerChoice;
    private FrameworkElement? announcementCard;
    private StackPanel? announcementItems;
    private DispatcherTimer? announcementRefreshTimer;

    private static HashSet<long> LoadDismissedAnnouncementIds()
    {
        try
        {
            string? stored = Windows.Storage.ApplicationData.Current.LocalSettings.Values["managed-announcement-dismissed"] as string;
            return (stored ?? "").Split(',', StringSplitOptions.RemoveEmptyEntries)
                .Select(value => long.TryParse(value, out var id) ? id : 0L)
                .Where(id => id > 0)
                .ToHashSet();
        }
        catch { return new HashSet<long>(); }
    }

    private static void SaveDismissedAnnouncementIds(HashSet<long> ids)
    {
        try
        {
            Windows.Storage.ApplicationData.Current.LocalSettings.Values["managed-announcement-dismissed"] =
                string.Join(",", ids.OrderBy(id => id));
        }
        catch { /* Local persistence must never interrupt VPN operations. */ }
    }

    private async Task DismissAnnouncementAsync(long id)
    {
        if (id < 1) return;
        var dismissed = LoadDismissedAnnouncementIds();
        dismissed.Add(id);
        SaveDismissedAnnouncementIds(dismissed);
        await RefreshClientAnnouncementAsync();
    }

    private async Task RefreshClientAnnouncementAsync()
    {
        if (closing || announcementCard == null || announcementItems == null) return;
        try
        {
            var announcements = await remoteGateway.AnnouncementsAsync();
            if (closing || announcementCard == null || announcementItems == null) return;
            var dismissed = LoadDismissedAnnouncementIds();
            var visibleAnnouncements = announcements
                .Where(item => item.Mandatory || !dismissed.Contains(item.Id))
                .ToArray();
            announcementItems.Children.Clear();
            foreach (var announcement in visibleAnnouncements)
            {
                var item = new StackPanel { Spacing = 6 };
                var label = Paragraph(announcement.Mandatory ? "Объявление · обязательное" : "Объявление");
                label.FontSize = 12;
                item.Children.Add(label);
                var title = Paragraph(announcement.Title);
                title.FontSize = 17;
                title.FontWeight = Microsoft.UI.Text.FontWeights.SemiBold;
                item.Children.Add(title);
                item.Children.Add(Paragraph(announcement.Body));
                var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
                if (announcement.ActionUrl is { } actionUrl)
                    actions.Children.Add(Button("Подробнее", () => LaunchAnnouncementActionAsync(actionUrl)));
                if (!announcement.Mandatory && announcement.Id > 0)
                    actions.Children.Add(Button("Скрыть", () => DismissAnnouncementAsync(announcement.Id)));
                if (actions.Children.Count > 0) item.Children.Add(actions);
                announcementItems.Children.Add(item);
            }
            announcementCard.Visibility = visibleAnnouncements.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
        }
        catch
        {
            // A temporary API outage must not affect VPN connection or startup.
            if (announcementItems.Children.Count == 0 && announcementCard != null)
                announcementCard.Visibility = Visibility.Collapsed;
        }
    }

    private static async Task LaunchAnnouncementActionAsync(string actionUrl)
    {
        if (!Uri.TryCreate(actionUrl, UriKind.Absolute, out var uri) ||
            uri.Scheme != Uri.UriSchemeHttps || string.IsNullOrWhiteSpace(uri.Host) ||
            !string.IsNullOrEmpty(uri.UserInfo)) return;
        try { await Windows.System.Launcher.LaunchUriAsync(uri); }
        catch { }
    }

    private FrameworkElement StartChoices()
    {
        var choices = new StackPanel { Spacing = 12 };
        choices.Children.Add(ActionRow("Есть ссылка или файл", "Вставьте wdtt:// или выданную HTTPS-ссылку. Можно открыть .wdtt или изображение QR-кода.",
            "Импортировать", () => BeginSetupAsync("link")));
        choices.Children.Add(ActionRow("Есть параметры подключения", "Введите адрес и пароль от владельца сервера. В режиме «Без аккаунта» ВК-хеши не нужны.",
            "Ввести вручную", () => BeginSetupAsync("manual")));
        startServerChoice = ActionRow("Есть свой Linux-сервер", "Добавьте доступ к серверу. Затем получите параметры владельца или установите TARVIS.",
            "Добавить сервер", () => BeginSetupAsync("server"));
        choices.Children.Add(startServerChoice);
        return choices;
    }

    private async Task BeginSetupAsync(string path)
    {
        if (path == "server" && !OwnerInterface) return;
        var candidates = profiles.Profiles.Where(p => !p.Managed).ToArray();
        if (candidates.Length == 0) throw new ProfileEditException("Все профили управляются сервисом. Удалите ненужный локальный профиль в его действиях, чтобы освободить место.");
        int suggested = Array.FindIndex(candidates, p => !ConnectionPresentation.HasConnection(p) && p.Server == null);
        if (suggested < 0) suggested = Array.FindIndex(candidates, p => p.Slot == profiles.SelectedSlot);
        var destination = new ComboBox { Header = "Профиль для настройки", ItemsSource = candidates.Select(p =>
            p.DisplayName + (!ConnectionPresentation.HasConnection(p) && p.Server == null ? " · пустой" : " · уже настроен")).ToArray(),
            SelectedIndex = Math.Max(0, suggested), HorizontalAlignment = HorizontalAlignment.Stretch };
        var panel = new StackPanel { Spacing = 12 };
        panel.Children.Add(Paragraph("Выберите место для подключения. Здесь сохраняются до трёх профилей. Сохранённые параметры не заменяются без подтверждения."));
        panel.Children.Add(destination);
        string title = path == "server" ? "Добавить свой сервер" : path == "manual" ? "Настроить вручную" : "Добавить по ссылке или из файла";
        if (await Dialog(title, panel, "Продолжить").ShowAsync() != ContentDialogResult.Primary) return;
        int slot = candidates[destination.SelectedIndex].Slot;
        if (slot != profiles.SelectedSlot) await SelectSlotAsync(slot);
        if (profiles.SelectedSlot != slot) return; // User declined discarding unsaved edits.
        if (path == "server")
        {
            NavigateTo("Мой сервер");
            await ConfigureServerAsync();
        }
        else if (path == "manual")
        {
            NavigateTo("Параметры профиля");
            if (!ConnectionPresentation.HasConnection(profiles.Profiles[slot])) mode.SelectedIndex = 0;
            DispatcherQueue.TryEnqueue(() => host.Focus(FocusState.Programmatic));
        }
        else
        {
            NavigateTo("Импорт и экспорт");
            DispatcherQueue.TryEnqueue(() => import.Focus(FocusState.Programmatic));
        }
    }

    private async Task AddConnectionAsync()
    {
        var panel = new StackPanel { Spacing = 12 };
        var link = new RadioButton { Content = "Ссылка, файл .wdtt или QR-код", IsChecked = true, GroupName = "add-path" };
        var manual = new RadioButton { Content = "Ввести параметры вручную", GroupName = "add-path" };
        var server = new RadioButton { Content = "Добавить свой Linux-сервер", GroupName = "add-path", Visibility = OwnerInterface ? Visibility.Visible : Visibility.Collapsed };
        panel.Children.Add(link); panel.Children.Add(manual); panel.Children.Add(server);
        if (await Dialog("Как добавить подключение?", panel, "Продолжить").ShowAsync() != ContentDialogResult.Primary) return;
        await BeginSetupAsync(server.IsChecked == true ? "server" : manual.IsChecked == true ? "manual" : "link");
    }

    private void BuildServerOverview()
    {
        AddCard("Доступ к своему серверу", "Сервер для администрирования и профиль VPN — разные настройки. Добавление SSH-доступа само по себе не включает VPN.", serverOverview,
            Button("Настроить SSH-доступ", ConfigureServerAsync));
        serverSetupSteps = Card("Подключение и установка", "Выберите действие для своего сервера.",
            ActionRow("Получить подключение", "Если TARVIS уже установлен, получите настройки владельца и примените их к выбранному профилю.", "Получить подключение", ApplyOwnerProfileAsync),
            ActionRow("Проверить и установить TARVIS", "Для нового сервера или проверки имеющейся установки. Мастер сначала проверит сервер и покажет план действий.", "Проверить сервер", () => { NavigateTo("Установка сервера"); return Task.CompletedTask; }));
        body.Children.Add(serverSetupSteps);
        serverTools = Card("Управление сервером", "Эти действия нужны владельцу сервера.",
            ActionRow("Клиенты и доступ", "Создание клиентов, сроки доступа и привязанные устройства.", "Клиенты", () => { NavigateTo("Клиенты сервера"); return Task.CompletedTask; }),
            ActionRow("Данные и обслуживание", "Резервные копии, настройки и обслуживание сервера.", "Резервные копии", () => { NavigateTo("Резервные копии"); return Task.CompletedTask; }));
        body.Children.Add(serverTools);
    }
}
