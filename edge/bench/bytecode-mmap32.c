/* M0-11B: build-time LuaJIT helper for emulators that ignore MAP_32BIT.
 * Preloaded only while generating wrk's bytecode.o; never linked into wrk.
 * Do not use MAP_FIXED: existing mappings must never be overwritten.
 */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <stdint.h>
#include <sys/types.h>
#include <sys/mman.h>

static int low_mapping(void *pointer, size_t length)
{
    uintptr_t address = (uintptr_t)pointer;
    return pointer != MAP_FAILED && address < UINT64_C(0x80000000) &&
           length <= UINT64_C(0x80000000) - address;
}

void *mmap(void *address, size_t length, int protection, int flags, int fd, off_t offset)
{
    static void *(*original)(void *, size_t, int, int, int, off_t);
    if (!original) {
        original = dlsym(RTLD_NEXT, "mmap");
        if (!original) {
            errno = ENOSYS;
            return MAP_FAILED;
        }
    }
    void *result = original(address, length, protection, flags, fd, offset);
    if (!(flags & MAP_32BIT) || result == MAP_FAILED || low_mapping(result, length)) {
        return result;
    }
    /* The emulator returned an address outside the requested low 2 GiB. */
    munmap(result, length);
    for (uintptr_t hint = 0x10000000; hint < 0x70000000; hint += 0x1000000) {
        result = original((void *)hint, length, protection, flags & ~MAP_32BIT, fd, offset);
        if (low_mapping(result, length)) {
            return result;
        }
        if (result != MAP_FAILED) {
            munmap(result, length);
        }
    }
    errno = ENOMEM;
    return MAP_FAILED;
}

/* LuaJIT builds with _FILE_OFFSET_BITS=64, so glibc redirects its calls here. */
void *mmap64(void *address, size_t length, int protection, int flags, int fd, off64_t offset)
{
    return mmap(address, length, protection, flags, fd, (off_t)offset);
}
