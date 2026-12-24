using System.Security.Cryptography;
using System.Text.Json;
using Tarvis.Core;

namespace Tarvis.Platform;

// The account bearer token is kept outside profile exports and protected for the
// current Windows user with DPAPI. The password is never persisted.
public sealed class UserAccountSessionVault : IAccountSessionVault
{
    private const int MaxBytes = 16 * 1024;
    private static readonly byte[] Entropy = "Tarvis.AccountSession.v1"u8.ToArray();
    private static readonly JsonSerializerOptions Json = new() { MaxDepth = 4, RespectNullableAnnotations = true };
    private readonly object gate = new();
    private readonly string directory = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Tarvis");
    private string FilePath => Path.Combine(directory, "account-session.dpapi");

    public AccountSession? Load()
    {
        lock (gate)
        {
            if (!File.Exists(FilePath)) return null;
            RejectLink(FilePath);
            using var file = new FileStream(FilePath, FileMode.Open, FileAccess.Read, FileShare.Read);
            if (file.Length is < 1 or > MaxBytes) throw new InvalidDataException("Account session vault size");
            byte[] encrypted = new byte[file.Length];
            file.ReadExactly(encrypted);
            byte[] plaintext = ProtectedData.Unprotect(encrypted, Entropy, DataProtectionScope.CurrentUser);
            try
            {
                if (plaintext.Length > MaxBytes) throw new InvalidDataException("Account session vault size");
                var session = JsonSerializer.Deserialize<AccountSession>(plaintext, Json)
                    ?? throw new InvalidDataException("Account session vault is invalid");
                Validate(session);
                return session;
            }
            finally
            {
                CryptographicOperations.ZeroMemory(encrypted);
                CryptographicOperations.ZeroMemory(plaintext);
            }
        }
    }

    public void Save(AccountSession session)
    {
        Validate(session);
        lock (gate)
        {
            Directory.CreateDirectory(directory);
            RejectLink(directory);
            byte[] plaintext = JsonSerializer.SerializeToUtf8Bytes(session, Json);
            string temporary = Path.Combine(directory, Guid.NewGuid().ToString("N") + ".tmp");
            byte[]? encrypted = null;
            try
            {
                if (plaintext.Length > MaxBytes) throw new InvalidDataException("Account session vault size");
                encrypted = ProtectedData.Protect(plaintext, Entropy, DataProtectionScope.CurrentUser);
                if (encrypted.Length > MaxBytes) throw new InvalidDataException("Account session vault size");
                using (var file = new FileStream(temporary, FileMode.CreateNew, FileAccess.Write, FileShare.None, 4096, FileOptions.WriteThrough))
                {
                    file.Write(encrypted);
                    file.Flush(true);
                }
                RejectLink(FilePath);
                File.Move(temporary, FilePath, overwrite: true);
            }
            finally
            {
                CryptographicOperations.ZeroMemory(plaintext);
                if (encrypted != null) CryptographicOperations.ZeroMemory(encrypted);
                if (File.Exists(temporary)) File.Delete(temporary);
            }
        }
    }

    public void Clear()
    {
        lock (gate)
        {
            if (!File.Exists(FilePath)) return;
            RejectLink(FilePath);
            File.Delete(FilePath);
        }
    }

    private static void Validate(AccountSession session)
    {
        if (string.IsNullOrWhiteSpace(session.Username) || session.Username.Length > 64 ||
            string.IsNullOrWhiteSpace(session.AccessToken) || session.AccessToken.Length > 256)
            throw new InvalidDataException("Account session values are invalid");
    }

    private static void RejectLink(string path)
    {
        if (File.Exists(path) && File.GetAttributes(path).HasFlag(FileAttributes.ReparsePoint) ||
            Directory.Exists(path) && File.GetAttributes(path).HasFlag(FileAttributes.ReparsePoint))
            throw new InvalidDataException("Account session path is invalid");
    }
}
