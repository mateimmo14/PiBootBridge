/* AArch64 UEFI application. Interface layouts follow UEFI 2.10. */
#include <stddef.h>
#include <stdint.h>

typedef uintptr_t Status;
typedef void *Handle;
typedef void *Event;
typedef uint16_t Char;
typedef struct { uint32_t first; uint16_t second, third; uint8_t rest[8]; } Guid;
typedef struct { uint64_t signature; uint32_t revision, size, crc, reserved; } Header;
typedef struct { uint16_t scan; Char unicode; } Key;
typedef struct Input Input;
typedef struct Output Output;
typedef struct File File;
typedef struct FS FS;
typedef struct { uint8_t type, subtype, len[2]; } Node;

struct Input {
    void *reset;
    Status (*read)(Input *, Key *);
    Event wait;
};
struct Output {
    void *reset;
    Status (*print)(Output *, const Char *);
    void *test, *query, *set_mode, *attribute;
    Status (*clear)(Output *);
};
struct File {
    uint64_t revision;
    Status (*open)(File *, File **, const Char *, uint64_t, uint64_t);
    Status (*close)(File *);
    void *delete;
    Status (*read)(File *, size_t *, void *);
};
struct FS { uint64_t revision; Status (*open)(FS *, File **); };
typedef struct {
    uint32_t revision;
    Handle parent;
    void *system_table;
    Handle device;
} LoadedImage;
typedef struct {
    Header header;
    void *raise_tpl, *restore_tpl, *allocate_pages, *free_pages, *memory_map;
    Status (*allocate_pool)(int, size_t, void **);
    Status (*free_pool)(void *);
    Status (*create_event)(uint32_t, uintptr_t, void *, void *, Event *);
    Status (*set_timer)(Event, int, uint64_t);
    Status (*wait)(size_t, Event *, size_t *);
    void *signal_event;
    Status (*close_event)(Event);
    void *check_event, *install_protocol, *reinstall_protocol, *uninstall_protocol;
    Status (*handle_protocol)(Handle, Guid *, void **);
    void *reserved, *register_notify, *locate_handle, *locate_path, *install_configuration;
    Status (*load_image)(uint8_t, Handle, Node *, void *, size_t, Handle *);
    Status (*start_image)(Handle, size_t *, Char **);
    void *exit, *unload, *exit_services, *monotonic, *stall, *watchdog;
    void *connect, *disconnect, *open_protocol, *close_protocol, *protocol_information, *protocols_per_handle;
    Status (*locate_handles)(int, Guid *, void *, size_t *, Handle **);
    void *locate_protocol, *install_multiple, *uninstall_multiple;
    Status (*crc32)(void *, size_t, uint32_t *);
} Boot;
typedef struct {
    Header header;
    Char *vendor;
    uint32_t revision;
    Handle input_handle;
    Input *input;
    Handle output_handle;
    Output *output;
    Handle error_handle;
    Output *error;
    void *runtime;
    Boot *boot;
} System;

static Guid loaded_image = {0x5b1b31a1, 0x9562, 0x11d2, {0x8e,0x3f,0x00,0xa0,0xc9,0x69,0x72,0x3b}};
static Guid filesystem = {0x964e5b22, 0x6459, 0x11d2, {0x8e,0x39,0x00,0xa0,0xc9,0x69,0x72,0x3b}};
static Guid device_path = {0x09576e91, 0x6d3f, 0x11d2, {0x8e,0x39,0x00,0xa0,0xc9,0x69,0x72,0x3b}};
static const Char loader[] = L"\\EFI\\BOOT\\BOOTAA64.EFI";
static const Status failure = ((Status)1 << (sizeof(Status)*8-1)) | 1;

typedef struct { uint32_t size, crc, same_disk; } Config;

static Status read_file(Boot *b, Handle h, const Char *path, size_t *size, void *target) {
    FS *fs;
    File *root, *file;
    Status status = b->handle_protocol(h, &filesystem, (void **)&fs);
    if (status) return status;
    status = fs->open(fs, &root);
    if (status) return status;
    status = root->open(root, &file, path, 1, 0);
    if (!status) {
        status = file->read(file, size, target);
        file->close(file);
    }
    root->close(root);
    return status;
}

static int choose(System *s) {
    Boot *b = s->boot;
    Input *in = s->input;
    Event events[2] = {in->wait, 0};
    size_t count = 1;
    if (!b->create_event(0x80000000, 0, 0, 0, &events[1])) {
        if (!b->set_timer(events[1], 2, 50000000)) count = 2;
        else b->close_event(events[1]);
    }

    int selection = 0;
    for (;;) {
        s->output->clear(s->output);
        s->output->print(s->output, L"PiBootBridge\r\n\r\n");
        s->output->print(s->output, selection ? L"  Boot installer / image\r\n> Choose a target disk in the installer\r\n"
                                             : L"> Boot installer / image\r\n  Choose a target disk in the installer\r\n");
        s->output->print(s->output, L"\r\nUp / Down to select, Enter to boot.\r\n");
        if (count == 2) s->output->print(s->output, L"Booting the default in 5 seconds.\r\n");

        size_t event;
        if (b->wait(count, events, &event)) {
            if (count == 2) b->close_event(events[1]);
            return -1;
        }
        if (event == 1) {
            b->close_event(events[1]);
            return 0;
        }
        Key key;
        if (in->read(in, &key)) continue;
        if (count == 2) {
            b->close_event(events[1]);
            count = 1;
        }
        if (key.unicode == '\r') return selection;
        if (key.scan == 1 || key.scan == 2) selection = 1 - selection;
        if (key.scan == 23) return -1;
    }
}

static Node *file_path(Boot *b, Handle device) {
    Node *base;
    if (b->handle_protocol(device, &device_path, (void **)&base)) return 0;

    size_t length = 0;
    const uint8_t *bytes = (const uint8_t *)base;
    while (length < 4096 && bytes[length] != 0x7f) {
        unsigned n = bytes[length+2] | ((unsigned)bytes[length+3] << 8);
        if (n < 4 || n > 4096-length) return 0;
        length += n;
    }
    if (length >= 4096 || bytes[length+1] != 0xff) return 0;

    uint8_t *path;
    size_t node = 4 + sizeof(loader);
    if (b->allocate_pool(2, length + node + 4, (void **)&path)) return 0;
    for (size_t i = 0; i < length; ++i) path[i] = bytes[i];
    uint8_t *next = path + length;
    next[0] = 4;
    next[1] = 4;
    next[2] = (uint8_t)node;
    next[3] = (uint8_t)(node >> 8);
    for (size_t i = 0; i < sizeof(loader); ++i) next[4+i] = ((const uint8_t *)loader)[i];
    next[node] = 0x7f;
    next[node+1] = 0xff;
    next[node+2] = 4;
    next[node+3] = 0;
    return (Node *)path;
}

static const uint8_t *disk_path(Boot *b, Handle device, size_t *length) {
    Node *base;
    if (b->handle_protocol(device, &device_path, (void **)&base)) return 0;
    const uint8_t *bytes = (const uint8_t *)base;
    for (size_t i = 0; i + 4 <= 4096;) {
        unsigned n = bytes[i+2] | ((unsigned)bytes[i+3] << 8);
        if (n < 4 || n > 4096-i || bytes[i] == 0x7f) return 0;
        if (bytes[i] == 4 && bytes[i+1] == 1) {
            if (!i || n != 42) return 0;
            *length = i;
            return bytes;
        }
        i += n;
    }
    return 0;
}

static int on_disk(Boot *b, Handle device, const uint8_t *disk, size_t length) {
    size_t other_length;
    const uint8_t *other = disk_path(b, device, &other_length);
    if (!other || other_length != length) return 0;
    for (size_t i = 0; i < length; ++i) {
        if (disk[i] != other[i]) return 0;
    }
    return 1;
}

static Handle locate_installer(Boot *b, Handle own_device, Config config) {
    size_t disk_length = 0;
    const uint8_t *disk = 0;
    if (config.same_disk) {
        disk = disk_path(b, own_device, &disk_length);
        if (!disk) return 0;
    }
    Handle *handles;
    size_t count;
    if (b->locate_handles(2, &filesystem, 0, &count, &handles)) return 0;

    void *data;
    if (b->allocate_pool(2, (size_t)config.size + 1, &data)) {
        b->free_pool(handles);
        return 0;
    }
    Handle device = 0;
    for (size_t i = 0; i < count; ++i) {
        if (handles[i] == own_device || (disk && !on_disk(b, handles[i], disk, disk_length))) continue;
        uint32_t checksum;
        size_t size = (size_t)config.size + 1;
        if (read_file(b, handles[i], loader, &size, data) || size != config.size ||
            b->crc32(data, size, &checksum) || checksum != config.crc) continue;
        if (device) {
            device = 0;
            break;
        }
        device = handles[i];
    }
    b->free_pool(data);
    b->free_pool(handles);
    return device;
}

static void wait_for_enter(System *s) {
    Key key;
    size_t event;
    do {
        if (s->boot->wait(1, &s->input->wait, &event)) return;
    } while (s->input->read(s->input, &key) || key.unicode != '\r');
}

Status efi_main(Handle image, System *s) {
    Boot *b = s->boot;
    LoadedImage *loaded;
    if (b->handle_protocol(image, &loaded_image, (void **)&loaded)) return failure;
    Config config = {0, 0, 0};
    size_t size = sizeof(config);
    if (read_file(b, loaded->device, L"\\PIBRIDGE.DAT", &size, &config) ||
        (size != 8 && size != sizeof(config)) || config.same_disk > 1 ||
        !config.size || config.size > 32*1024*1024) return failure;

    int selection = choose(s);
    if (selection < 0) return 0;
    if (selection == 1) {
        s->output->print(s->output, L"\r\nSelect Install, then Storage or Partitioning inside the installer.\r\n"
                                 L"Choose a different destination disk. Keep the installer and firmware media intact.\r\n"
                                 L"Review the layout before you let the installer write to the disk.\r\n"
                                 L"\r\nPress Enter to launch the installer.\r\n");
        wait_for_enter(s);
    }
    Handle device = locate_installer(b, loaded->device, config);
    Node *path = device ? file_path(b, device) : 0;
    if (!path) {
        s->output->print(s->output, config.same_disk
            ? L"\r\nCould not find the original installer partition on this USB.\r\n"
            : L"\r\nInstaller USB missing or ambiguous. Connect one copy of the scanned USB.\r\n");
        s->output->print(s->output, L"Press Enter to return to firmware.\r\n");
        wait_for_enter(s);
        return failure;
    }
    Handle child;
    Status status = b->load_image(0, image, path, 0, 0, &child);
    b->free_pool(path);
    if (!status) status = b->start_image(child, 0, 0);
    if (status) {
        s->output->print(s->output, L"\r\nUEFI could not launch the installer. Press Enter to return.\r\n");
        wait_for_enter(s);
    }
    return status;
}
