#ifndef NEBULA_STACK_H
#define NEBULA_STACK_H

#include <stdint.h>
#include "Zend/zend_execute.h"

uint64_t nebula_stack_hash(zend_execute_data *ex);

#endif
