/* The errors and exceptions of a unit, by site, see errors.h. */
#include "errors.h"

#include <string.h>

void nebula_errors_reset(nebula_errors *e, nebula_error_site *storage, uint32_t capacity)
{
    e->sites = storage;
    e->capacity = storage ? capacity : 0;
    e->count = 0;
    e->left_out = 0;
}

static bool same_site(const nebula_error_site *s, uint8_t kind, uint16_t type, const char *file, size_t file_len,
                      uint32_t line)
{
    return s->line == line && s->kind == kind && s->type == type && s->file_len == file_len
        && memcmp(s->file, file, file_len) == 0;
}

nebula_error_site *nebula_errors_add(nebula_errors *e, uint8_t kind, uint16_t type, const char *file, size_t file_len,
                                     uint32_t line, const char *message, size_t message_len, uint64_t offset_ns)
{
    if (file_len > NEBULA_MAX_ERROR_FILE) {
        file_len = NEBULA_MAX_ERROR_FILE;
    }
    /* A linear search over at most NEBULA_MAX_ERROR_SITES, the line compared first. */
    for (uint32_t i = 0; i < e->count; i++) {
        nebula_error_site *s = &e->sites[i];
        if (same_site(s, kind, type, file, file_len, line)) {
            if (s->count < UINT32_MAX) {
                s->count++;
            }
            return NULL;
        }
    }
    if (e->count == e->capacity) {
        e->left_out++;
        return NULL;
    }
    if (message_len > NEBULA_MAX_ERROR_MESSAGE) {
        message_len = NEBULA_MAX_ERROR_MESSAGE;
    }
    nebula_error_site *s = &e->sites[e->count++];
    s->kind = kind;
    s->type = type;
    s->line = line;
    s->count = 1;
    s->first_offset_ns = offset_ns;
    s->file_len = (uint16_t)file_len;
    s->message_len = (uint16_t)message_len;
    s->frame_count = 0;
    if (file_len) {
        memcpy(s->file, file, file_len);
    }
    if (message_len) {
        memcpy(s->message, message, message_len);
    }
    return s;
}

static size_t site_size(const nebula_error_site *s)
{
    return 1 + 2 + 4 + 8 + 2 + s->message_len + 2 + s->file_len + 4 + 2 + 4 * (size_t)s->frame_count;
}

static void write_site(nebula_writer *w, uint8_t kind, uint16_t type, uint32_t count, uint64_t offset_ns,
                       const char *message, size_t message_len, const char *file, size_t file_len, uint32_t line,
                       const uint32_t *frames, uint16_t frame_count)
{
    nebula_put_u8(w, kind);
    nebula_put_u16(w, type);
    nebula_put_u32(w, count);
    nebula_put_u64(w, offset_ns);
    nebula_put_str(w, message, message_len);
    nebula_put_str(w, file, file_len);
    nebula_put_u32(w, line);
    nebula_put_u16(w, frame_count);
    nebula_put_u32_array(w, frames, frame_count);
}

bool nebula_errors_write(const nebula_errors *e, nebula_writer *w, uint32_t *next)
{
    for (; *next < e->count; (*next)++) {
        const nebula_error_site *s = &e->sites[*next];
        if (nebula_writer_room(w) < site_size(s)) {
            return false;
        }
        write_site(w, s->kind, s->type, s->count, s->first_offset_ns, s->message, s->message_len, s->file,
                   s->file_len, s->line, s->frames, s->frame_count);
    }
    if (e->left_out > 0) {
        const size_t left_out_size = 1 + 2 + 4 + 8 + 2 + 2 + 4 + 2;
        if (nebula_writer_room(w) < left_out_size) {
            return false;
        }
        uint32_t count = e->left_out > UINT32_MAX ? UINT32_MAX : (uint32_t)e->left_out;
        static const uint32_t no_frames[1] = {0};
        write_site(w, NEBULA_ERROR_LEFT_OUT, 0, count, 0, "", 0, "", 0, 0, no_frames, 0);
    }
    return true;
}
