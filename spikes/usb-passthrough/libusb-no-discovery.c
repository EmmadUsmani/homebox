/* Spike only. Mirror the libusb 1.0.29 ABI so the host needs no -dev package.
 * QEMU 10.2 calls libusb_init even with an explicit hostdevice. Keep the
 * normal QEMU socket filter and initialize libusb without a hotplug socket.
 */
typedef struct libusb_context libusb_context;
struct libusb_init_option {
    int option;
    union {
        int integer;
        void (*log_callback)(libusb_context *, int, const char *);
    } value;
};
extern int libusb_init_context(libusb_context **ctx,
                               const struct libusb_init_option options[],
                               int num_options);

int libusb_init(libusb_context **ctx)
{
    const struct libusb_init_option no_discovery = { .option = 2 };
    return libusb_init_context(ctx, &no_discovery, 1);
}
